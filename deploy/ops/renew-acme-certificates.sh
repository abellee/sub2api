#!/bin/sh
set -eu

CF_Token=$(cat "${CREDENTIALS_DIRECTORY:?}/cloudflare-token")
export CF_Token
exec /root/.acme.sh/acme.sh --cron --home /root/.acme.sh
