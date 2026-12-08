#!/bin/bash
# Starts the three programs; if any one stops, the container stops and the host restarts it.
set -u
mkdir -p /data
export HTTP_ADDR=127.0.0.1:8080 TCP_ADDR=127.0.0.1:9090 UDP_ADDR=127.0.0.1:9091
export GRPC_ADDR=127.0.0.1:9092 GRPC_TARGET=127.0.0.1:9092
export BACKEND_DB_PATH=/data/backend.db CATALOG_DB_PATH=/data/catalog.db
: "${JWT_SECRET:?set JWT_SECRET}" "${ADMIN_TOKEN:?set ADMIN_TOKEN}"
/app/catalog & sleep 2
/app/backend & sleep 2
MANGAHUB_WEB_ADDR="0.0.0.0:${PORT:-3100}" MANGAHUB_API_URL=http://127.0.0.1:8080 \
MANGAHUB_TCP_ADDR=127.0.0.1:9090 MANGAHUB_UDP_ADDR=127.0.0.1:9091 /app/web &
wait -n
exit 1
