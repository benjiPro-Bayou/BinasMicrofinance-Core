# The office portal. Build from the folder frontend:
#   docker build -f ../deploy/docker/office-portal.Dockerfile --build-arg RELEASE=1.0.0 .
FROM node:24-slim AS build
WORKDIR /src
COPY . .
# Only the packages of this portal, not those of the phone apps.
# Behind a company proxy, give its certificates: --secret id=ca,src=<file>
RUN --mount=type=secret,id=ca,required=false \
    if [ -e /run/secrets/ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/ca; fi; \
    npm ci --no-audit --no-fund --workspace @binas/office-portal --include-workspace-root
RUN NEXT_TELEMETRY_DISABLED=1 npm run build --workspace @binas/office-portal

# No shell, no package manager, not root.
FROM gcr.io/distroless/nodejs24-debian13:nonroot
ARG RELEASE=development
ENV BINAS_RELEASE=$RELEASE NODE_ENV=production PORT=3000 HOSTNAME=0.0.0.0 NEXT_TELEMETRY_DISABLED=1
WORKDIR /app
COPY --from=build /src/apps/office-portal/.next/standalone ./
COPY --from=build /src/apps/office-portal/.next/static ./apps/office-portal/.next/static
EXPOSE 3000
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=5s --timeout=5s --start-period=20s --retries=3 \
  CMD ["/nodejs/bin/node", "-e", "fetch('http://127.0.0.1:3000/office/health').then(r => process.exit(r.ok ? 0 : 1), () => process.exit(1))"]
CMD ["apps/office-portal/server.js"]
