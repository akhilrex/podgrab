ARG GO_VERSION=1.27
ARG ALPINE_VERSION=3.25

FROM golang:${GO_VERSION}-alpine${ALPINE_VERSION} AS builder

RUN apk add --no-cache build-base git

ENV CGO_ENABLED=1

RUN mkdir -p /api
WORKDIR /api

COPY go.mod .
COPY go.sum .
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o ./app ./main.go

FROM alpine:${ALPINE_VERSION}

LABEL org.opencontainers.image.source="https://github.com/kmagameguy/podgrab"

ENV CONFIG=/config
ENV DATA=/assets
ENV UID=998
ENV PID=100
ENV GIN_MODE=release

VOLUME ["/config", "/assets"]

RUN apk add --no-cache ca-certificates

RUN mkdir -p /config /assets /api && \
    chmod 777 /config /assets

WORKDIR /api

COPY --from=builder /api/app .
COPY client ./client
COPY webassets ./webassets

EXPOSE 8080

ENTRYPOINT ["./app"]
