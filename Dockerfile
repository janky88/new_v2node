# Build go
FROM golang:1.27.3-alpine AS builder
WORKDIR /app
COPY . .
ENV CGO_ENABLED=0
RUN GOEXPERIMENT=jsonv2 go mod download
RUN GOEXPERIMENT=jsonv2 go build -v -o v2node

# Release
FROM  alpine
# 安装必要的工具包
RUN  apk --update --no-cache add tzdata ca-certificates \
    && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime
RUN mkdir /etc/v2node/
COPY --from=builder /app/v2node /usr/local/bin

COPY --from=builder /app/LICENSE /usr/share/licenses/v2node/LICENSE
COPY --from=builder /app/third_party/tsubasa/LICENSE /usr/share/licenses/tsubasa/LICENSE
COPY --from=builder /app/third_party/tsubasa/NOTICE /usr/share/licenses/tsubasa/NOTICE

ENTRYPOINT [ "v2node", "server", "--config", "/etc/v2node/config.json"]
