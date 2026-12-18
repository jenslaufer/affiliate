FROM node:22.23.5-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# Vite inlines these at build time. src/api/schema.d.ts is committed, so no Go toolchain is needed.
ARG VITE_OIDC_ISSUER_URL
ARG VITE_OIDC_CLIENT_ID
RUN test -n "$VITE_OIDC_ISSUER_URL" && test -n "$VITE_OIDC_CLIENT_ID" \
 || { echo "VITE_OIDC_ISSUER_URL and VITE_OIDC_CLIENT_ID must be set (.env)" >&2; exit 1; }
RUN npm run build

# Unprivileged nginx: runs as uid 101 and listens on 8080.
FROM nginxinc/nginx-unprivileged:1.31.7-alpine
# The image renders templates/*.template into conf.d at start, substituting env vars
# (OIDC_ISSUER_ORIGIN, set in docker-compose.yml).
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
