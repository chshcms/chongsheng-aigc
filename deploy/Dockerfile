# ===== 后端服务镜像（Go 静态二进制 + distroless） =====
FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN go build -trimpath -ldflags "-s -w" -o /out/server ./cmd/server \
 && go build -trimpath -ldflags "-s -w" -o /out/csctl ./cmd/csctl

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/server /app/server
COPY --from=build /out/csctl /app/csctl
COPY server/config /app/config
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
CMD ["--role=all"]
