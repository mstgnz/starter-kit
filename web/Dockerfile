# Same Node version as the repository's .nvmrc, which CI reads; they move together. No
# tests here: make check runs the gate before this build. There is no public/ folder to copy.
FROM node:26.14.0-alpine AS deps
WORKDIR /app
COPY package.json package-lock.json .npmrc ./
RUN npm ci

FROM node:26.14.0-alpine AS build
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
COPY --from=deps /app/node_modules ./node_modules
COPY . .
RUN npm run build

# The standalone server only, owned by root and run as the unprivileged node user, so the
# process cannot change its own code. Configuration comes from the environment at start
# (src/lib/config.ts); nothing is baked in.
FROM node:26.14.0-alpine
WORKDIR /app
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0
COPY --from=build /app/.next/standalone ./
COPY --from=build /app/.next/static ./.next/static
USER node
EXPOSE 3000
CMD ["node", "server.js"]
