"""Offline deployment script tests. No real Docker or MySQL calls are made."""
import gzip
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]


class DeploymentScripts(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        shutil.copytree(ROOT / "deploy", self.root / "deploy")
        shutil.copy(ROOT / ".env.example", self.root / ".env.example")
        shutil.copy(ROOT / "Makefile", self.root / "Makefile")
        (self.root / "web").mkdir()
        (self.root / "web/qr.jpg").write_bytes(b"test-qr")
        (self.root / ".env").write_text("# Mock-only dotenv\n")
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.env = dict(os.environ, PATH=str(self.bin) + ":" + os.environ["PATH"],
                        CALL_LOG=str(self.root / "calls"), CARD_ENCRYPTION_KEY="a" * 64,
                        ADMIN_TOKEN="b" * 64, GC_CALLBACK_SECRET="c" * 64,
                        MYSQL_PASSWORD="test-password", TG_BOT_TOKEN="test-token",
                        TG_CHAT_ID="-1", TG_ADMIN_IDS="1", RESEND_API_KEY="test-key",
                        RESEND_FROM_EMAIL="shop@example.test")
        self.executable("docker", """#!/usr/bin/env python3
import os, subprocess, sys
args=sys.argv[1:]
with open(os.environ['CALL_LOG'],'a') as f:f.write(' '.join(args[:4])+'\\n')
if args[:2]==['compose','build'] and os.environ.get('FAIL_BUILD'):sys.exit(1)
if '--entrypoint' in args:
    sys.exit(subprocess.run(['sh','-ec',args[-1]]).returncode)
sys.exit(0)
""")
        self.executable("mysqldump", """#!/bin/sh
printf 'CREATE TABLE demo(id INT);\\n'
[ -z "${FAIL_DUMP:-}" ]
""")

    def executable(self, name, content):
        path = self.bin / name
        path.write_text(content)
        path.chmod(0o755)

    def run_script(self, script, *args, **updates):
        return subprocess.run([str(self.root / "deploy" / script), *args],
                              env=dict(self.env, **updates), text=True, capture_output=True)

    def test_release_success_and_no_secret_output(self):
        result = self.run_script("release.sh", "v0.1.0-test")
        self.assertEqual(result.returncode, 0, result.stderr)
        calls = (self.root / "calls").read_text()
        self.assertLess(calls.index("compose build"), calls.index("compose up"))
        self.assertIn("Release v0.1.0-test is healthy", result.stdout)
        self.assertIn("APP_VERSION=v0.1.0-test", (self.root / ".env").read_text())
        for key in ("ADMIN_TOKEN", "GC_CALLBACK_SECRET", "CARD_ENCRYPTION_KEY", "MYSQL_PASSWORD"):
            self.assertNotIn(self.env[key], result.stdout + result.stderr)

    def test_failed_build_does_not_migrate_or_start(self):
        result = self.run_script("release.sh", "v0.1.0", FAIL_BUILD="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("compose run", (self.root / "calls").read_text())
        self.assertNotIn("compose up", (self.root / "calls").read_text())

    def test_invalid_release_version(self):
        result = self.run_script("release.sh", "bad;tag")
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.root / "calls").exists())

    def test_preflight_rejects_placeholder(self):
        result = self.run_script("preflight.sh", MYSQL_PASSWORD="replace-with-password")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("replace-with-password", result.stdout + result.stderr)

    def test_missing_qr_fails_before_docker(self):
        (self.root / "web/qr.jpg").unlink()
        self.assertNotEqual(self.run_script("preflight.sh").returncode, 0)
        self.assertFalse((self.root / "calls").exists())

    def test_init_generates_keys_and_preserves_existing_config(self):
        (self.root / ".env").unlink()
        result = self.run_script("init.sh")
        self.assertEqual(result.returncode, 0, result.stderr)
        content = (self.root / ".env").read_text()
        keys = [line.split("=", 1)[1] for line in content.splitlines()
                if line.startswith(("CARD_ENCRYPTION_KEY=", "ADMIN_TOKEN=", "GC_CALLBACK_SECRET="))]
        self.assertEqual(len(keys), 3)
        self.assertEqual(len(set(keys)), 3)
        for key in keys:
            self.assertRegex(key, r"^[a-f0-9]{64}$")
            self.assertNotIn(key, result.stdout + result.stderr)
        self.assertEqual((self.root / ".env").stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.run_script("init.sh").returncode, 0)
        self.assertEqual((self.root / ".env").read_text(), content)

    def test_make_deploy_passes_version(self):
        result = subprocess.run(["make", "deploy", "VERSION=v0.2.0"], cwd=self.root,
                                env=self.env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("APP_VERSION=v0.2.0", (self.root / ".env").read_text())

    def test_db_init_requires_private_files(self):
        result = self.run_script("db-init.sh")
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.root / "calls").exists())

    def test_db_init_reads_private_sql_without_exposing_password(self):
        (self.root / ".mysql-admin.cnf").write_text("[client]\npassword=admin-secret\n")
        (self.root / ".mysql-init.sql").write_text("CREATE DATABASE applygc; -- test-secret\n")
        self.executable("mysql", "#!/bin/sh\ncat > \"$CALL_LOG\"\n".replace('\"', '"'))
        result = self.run_script("db-init.sh")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("CREATE DATABASE applygc", (self.root / "calls").read_text())
        self.assertNotIn("admin-secret", result.stdout + result.stderr)
        self.assertNotIn("test-secret", result.stdout + result.stderr)

    def test_backup_success_and_failure_cleanup(self):
        options = self.root / "mysql.cnf"
        options.write_text("[client]\n")
        out = self.root / "backups"
        result = self.run_script("backup.sh", str(options), str(out))
        self.assertEqual(result.returncode, 0, result.stderr)
        files = list(out.glob("*.sql.gz"))
        self.assertEqual(len(files), 1)
        with gzip.open(files[0], "rt") as backup:
            self.assertIn("CREATE TABLE demo", backup.read())
        self.assertEqual(files[0].stat().st_mode & 0o777, 0o600)
        result = self.run_script("backup.sh", str(options), str(out), FAIL_DUMP="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(len(list(out.glob("*.sql.gz"))), 1)
        self.assertEqual(list(out.glob(".backup.*")), [])


if __name__ == "__main__":
    unittest.main()
