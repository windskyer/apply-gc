FROM golang:1.25-alpine AS build
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -o /api ./cmd/api
FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D app
WORKDIR /app/server
COPY --from=build /api ./api
COPY web/ /app/web/
USER app
EXPOSE 8080
CMD ["./api"]
