FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine AS build

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

RUN set -eux; \
    GOARM=""; \
    if [ "$TARGETARCH" = "arm" ] && [ -n "$TARGETVARIANT" ]; then GOARM="${TARGETVARIANT#v}"; fi; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" GOARM="$GOARM" \
    go build -trimpath -ldflags "-s -w -X main.Version=0.1.1" -o /cacao .

FROM alpine:3 AS certificates
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=certificates /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /cacao /usr/bin/cacao
VOLUME /var/lib/cacao
EXPOSE 80 443
ENTRYPOINT ["/usr/bin/cacao"]
CMD ["--storage=/var/lib/cacao"]
