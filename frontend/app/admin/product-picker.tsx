import { ChevronDown } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { AdminProduct } from '@/lib/api';

type Props = { products: AdminProduct[]; value: string; onChange: (id: string) => void };

export function ProductPicker({ products, value, onChange }: Props) {
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const [open, setOpen] = useState(false);
  const [index, setIndex] = useState(-1);
  const selected = products.find(p => p.id === value);
  const keyword = value.trim().toLowerCase();
  const options = selected || !keyword ? products : products.filter(p =>
    p.id.toLowerCase().includes(keyword) || p.name.toLowerCase().includes(keyword)
  );

  useEffect(() => {
    if (open && index >= 0) list.current?.children[index]?.scrollIntoView({ block: 'nearest' });
  }, [open, index]);

  function expand() {
    setIndex(selected ? products.indexOf(selected) : -1);
    setOpen(true);
  }

  function choose(product: AdminProduct) {
    onChange(product.id);
    setOpen(false);
  }

  return (
    <div className="product-picker">
      <label htmlFor="inventory-product">商品 ID</label>
      <div className="picker-control">
        <input ref={input} id="inventory-product" required autoComplete="off"
          role="combobox" aria-expanded={open} aria-controls="product-options" aria-autocomplete="list"
          aria-activedescendant={open && options[index] ? 'product-option-' + index : undefined}
          placeholder="搜索商品 ID 或名称" value={value}
          onFocus={expand} onClick={() => { if (!open) expand(); }}
          onBlur={() => setOpen(false)}
          onChange={e => { onChange(e.target.value); setIndex(-1); setOpen(true); }}
          onKeyDown={e => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === 'Escape') setOpen(false);
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault();
              setOpen(true);
              if (!options.length) return;
              setIndex(i => e.key === 'ArrowDown' ? (i + 1) % options.length : i <= 0 ? options.length - 1 : i - 1);
            }
            if (open && e.key === 'Enter') {
              e.preventDefault();
              const match = options[index] ?? options[0];
              if (match) choose(match);
            }
          }}/>
        <button type="button" tabIndex={-1} aria-label={open ? '收起商品列表' : '展开商品列表'}
          onMouseDown={e => e.preventDefault()} onClick={() => {
            if (open) setOpen(false);
            else { input.current?.focus(); expand(); }
          }}><ChevronDown size={17}/></button>
      </div>
      {open && <div className="picker-menu">
        <ul ref={list} id="product-options" role="listbox" aria-label="商品列表">
          {options.map((p, i) => (
            <li key={p.id} id={'product-option-' + i} role="option" aria-selected={p.id === value}
              className={index === i ? 'highlight' : ''}
              onMouseDown={e => e.preventDefault()} onClick={() => choose(p)}>
              <code>{p.id}</code>
              <span>{p.name}{!p.active && <small>已下架</small>}</span>
              <span className="picker-stock">可售 {p.stock} 张</span>
            </li>
          ))}
        </ul>
        {!options.length && <p role="status">{products.length ? '未找到匹配商品，请检查 ID 或名称' : '暂无商品，请先在商品设置中添加'}</p>}
      </div>}
    </div>
  );
}
