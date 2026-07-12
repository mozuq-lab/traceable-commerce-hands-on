# Build from the repository root (the api module replaces
# traceable-commerce/proto with ../../proto):
#   docker build -f services/api/Dockerfile -t traceable-commerce/api .
FROM golang:1.26.4-alpine AS build
WORKDIR /src
COPY proto/ proto/
COPY services/api/ services/api/
WORKDIR /src/services/api
RUN go mod download
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
EXPOSE 8080
ENTRYPOINT ["/api"]
