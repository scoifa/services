FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
ARG TARGETOS
ARG TARGETARCH
ARG RELEASE=dev
COPY go.mod main.go ./
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w -X main.release=$RELEASE" -o /status-service .

FROM scratch
COPY --from=build /status-service /status-service
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --retries=3 \
    CMD ["/status-service", "-check", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/status-service"]