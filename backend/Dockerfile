FROM node:22-alpine AS frontend
WORKDIR /frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.25-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -o /api ./cmd/api
FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D app
WORKDIR /app/backend
COPY --from=build /api ./api
# Keep merchant-supplied QR images; serve the generated Next.js pages.
COPY web/ /app/web/
COPY --from=frontend /frontend/out/ /app/web/
USER app
EXPOSE 8080
CMD ["./api"]
