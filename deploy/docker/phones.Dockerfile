# The two phone apps as pages for a browser, only for a test copy that somebody
# tries by hand. A browser keeps the key of the phone less safe than a phone
# does, so this is never part of a release. Build from the folder frontend:
#   docker build -f ../deploy/docker/phones.Dockerfile -t binas-phones:try-out .
FROM node:24-slim AS build
WORKDIR /src
COPY . .
# Behind a company proxy, give its certificates: --secret id=ca,src=<file>
RUN --mount=type=secret,id=ca,required=false \
    if [ -e /run/secrets/ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/ca; fi; \
    npm ci --no-audit --no-fund --workspace @binas/client-app --workspace @binas/field-app --include-workspace-root
RUN npm run build --workspace @binas/client-app && npm run build --workspace @binas/field-app

FROM gcr.io/distroless/nodejs24-debian13:nonroot
WORKDIR /app
COPY --from=build /src/apps/client-app/dist ./apps/client-app/dist
COPY --from=build /src/apps/field-app/dist ./apps/field-app/dist
COPY --from=build /src/tests/phone.mjs ./tests/
CMD ["tests/phone.mjs"]
