# syntax=docker/dockerfile:1.7

FROM golang:1.26.2-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

ENV CGO_ENABLED=0
ENV GOOS=linux

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/Gophorward .

FROM alpine:3.20

RUN addgroup -S coder && adduser -S -G coder coder
RUN apk add --no-cache ca-certificates tini

COPY --from=build /out/Gophorward /usr/local/bin/Gophorward

USER coder
WORKDIR /home/coder

ENV APP_ENV=prod
ENV ADDR=:8080

EXPOSE 8080

ENTRYPOINT ["/sbin/tini", "--"]
CMD ["/usr/local/bin/Gophorward"]