# Go のビルドのキャッシュに足すもの。ふだんは空で、CI が前に保存したものを --build-context go-build-cache=<ディレクトリ> で渡す
FROM scratch AS go-build-cache

# Docker Hub の匿名の取得の回数制限を避けるため、Google のミラー（mirror.gcr.io）から取得する
FROM mirror.gcr.io/library/golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build

ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd/ cmd/
COPY internal/ internal/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=bind,from=go-build-cache,target=/go-build-cache \
    cp -r /go-build-cache/. /root/.cache/go-build/ && \
    go build -trimpath -ldflags="-s -w" -o /out/notify-schedule ./cmd/notify-schedule

# ビルドのあとのキャッシュを取り出す（CI が保存するため。ふだんのビルドでは実行されない）
FROM build AS go-build-cache-copy
RUN --mount=type=cache,target=/root/.cache/go-build cp -r /root/.cache/go-build /go-build-cache

FROM scratch AS go-build-cache-export
COPY --from=go-build-cache-copy /go-build-cache /

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

COPY --from=build /out/notify-schedule /notify-schedule
ENTRYPOINT ["/notify-schedule"]
