FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=1.4.0
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/mailtd/mailtd-cli/cmd.Version=${VERSION}" -o /out/mailtd .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 mailtd
LABEL org.opencontainers.image.source="https://github.com/mailtd/mailtd-cli" \
      org.opencontainers.image.description="Temporary email CLI and MCP server for AI agents (Mail.td)" \
      org.opencontainers.image.licenses="MIT" \
      io.modelcontextprotocol.server.name="io.github.mailtd/mailtd-cli"
COPY --from=builder /out/mailtd /usr/local/bin/mailtd
USER mailtd
ENV HOME=/tmp
ENTRYPOINT ["/usr/local/bin/mailtd", "mcp"]
