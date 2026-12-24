# The core program. Build from the folder backend:
#   docker build -f ../deploy/docker/core.Dockerfile --build-arg RELEASE=1.0.0 .
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
# Behind a company proxy, give its certificates: --secret id=ca,src=<file>
RUN --mount=type=secret,id=ca,target=/etc/ssl/certs/ca-certificates.crt,required=false go mod download
COPY . .
ARG RELEASE=development
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /core ./core/cmd/core

# No shell, no package manager, not root.
FROM gcr.io/distroless/static-debian13:nonroot
ARG RELEASE=development
ENV BINAS_RELEASE=$RELEASE
COPY --from=build /core /core
EXPOSE 8080
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=5s --timeout=5s --start-period=20s --retries=3 CMD ["/core", "health"]
ENTRYPOINT ["/core"]
CMD ["serve"]
