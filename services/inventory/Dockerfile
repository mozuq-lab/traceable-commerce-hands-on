# Build from the repository root (the inventory module replaces
# traceable-commerce/proto with ../../proto):
#   docker build -f services/inventory/Dockerfile -t traceable-commerce/inventory .
FROM golang:1.26.4-alpine AS build
WORKDIR /src
COPY proto/ proto/
COPY services/inventory/ services/inventory/
WORKDIR /src/services/inventory
RUN go mod download
RUN CGO_ENABLED=0 go build -o /out/inventory ./cmd/inventory

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/inventory /inventory
EXPOSE 8081 50051
ENTRYPOINT ["/inventory"]
