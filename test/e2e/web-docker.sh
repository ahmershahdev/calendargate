#!/usr/bin/env bash
set -euo pipefail

image="${WEB_IMG:-calendargate-web:e2e}"
docker build -f web/Dockerfile -t "$image" .
container="$(docker run -d --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  -p 127.0.0.1::4173 "$image")"
cleanup() {
  docker logs "$container"
  docker rm -f "$container" >/dev/null
}
trap cleanup EXIT
origin="http://$(docker port "$container" 4173/tcp)"
curl -fsS --retry 12 --retry-all-errors --retry-delay 1 --max-time 5 "$origin/" >/dev/null
test "$(docker exec "$container" id -u)" -ne 0
curl -fsSI "$origin/" | tr -d '\r' | grep -iFx 'X-Content-Type-Options: nosniff'
curl -fsS "$origin/sitemap.xml" | grep -F '<loc>https://calendargate.ahmershah.dev/</loc>'
curl -fsS "$origin/social.png" -o /dev/null
test "$(curl -fsS "$origin/llms.txt")" = "$(<llms.txt)"
test "$(curl -fsS "$origin/llms-full.txt")" = "$(<llms-full.txt)"
(cd test/e2e && CALENDARGATE_URL="$origin" npm test)
