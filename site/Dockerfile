# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/resume-site .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/resume-site /resume-site
VOLUME /data
ENV CACHE_DIR=/data LISTEN=:8080
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=1m --timeout=5s CMD ["/resume-site", "healthcheck"]
ENTRYPOINT ["/resume-site"]
