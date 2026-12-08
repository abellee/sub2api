#!/bin/sh
set -eu

/usr/bin/docker exec openresty openresty -t
/usr/bin/docker exec openresty openresty -s reload
