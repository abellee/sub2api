#!/usr/bin/env bash
# Exercise the actual EasyPay client without importing the gateway's private SDKs.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir -p "$work/internal/payment/provider"
cp ../backend/internal/payment/types.go "$work/internal/payment/"
cp ../backend/internal/payment/provider/easypay.go "$work/internal/payment/provider/"
cp go.mod go.sum *.go testdata/compat_test.go "$work/"
cd "$work"
go mod edit -module github.com/Wei-Shaw/sub2api
go test -mod=readonly -run '^TestEasyPayClient$' .
