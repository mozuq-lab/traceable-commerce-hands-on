# Build from the repository root:
#   docker build -f services/assistant/Dockerfile -t traceable-commerce/assistant .
# The service runs through tsx (a devDependency), so this lab image installs
# the full dependency tree instead of adding a compile step — see
# docs/architecture.md (M14).
FROM node:24.14.0-alpine
WORKDIR /app
COPY services/assistant/package.json services/assistant/package-lock.json ./
RUN npm ci
COPY services/assistant/tsconfig.json ./
COPY services/assistant/src/ src/
EXPOSE 8082
USER node
CMD ["node_modules/.bin/tsx", "src/index.ts"]
