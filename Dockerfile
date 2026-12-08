# One container runs the catalog, the backend and the web client.
# Only the web port is public; TCP/UDP/gRPC stay inside the container.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0
RUN go build -o /out/catalog ./cmd/catalog \
 && go build -o /out/backend ./cmd/backend \
 && go build -o /out/web ./cmd/web

FROM alpine:3.20
RUN apk add --no-cache bash ca-certificates
COPY --from=build /out/ /app/
COPY deploy/start.sh /app/start.sh
RUN chmod +x /app/start.sh
WORKDIR /app
CMD ["/app/start.sh"]
