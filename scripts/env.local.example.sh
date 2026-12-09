# Copy to scripts/env.local.sh (gitignored) and fill in the internal endpoints.
export RSG_REGISTRY="registry.example.internal"            # image prefix: $RSG_REGISTRY/library/postgres:18-alpine
export GOPROXY="https://go-proxy.example.internal/"
export GOSUMDB="sum.golang.org https://go-sumdb.example.internal"
export npm_config_registry="https://npm.example.internal/"
export RSG_OSV_BASE="https://osv-mirror.example.internal/osv-vulnerabilities"
