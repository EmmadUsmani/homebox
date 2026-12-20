#!/bin/sh
set -eu

dir=/etc/homebox-agent-proxy
hosts=$(mktemp)
trap 'rm -f "$hosts"' EXIT HUP INT TERM
sed '/# homebox-agent-proxy$/d' /etc/hosts > "$hosts"
cat "$hosts" > /etc/hosts
rm -f /usr/local/bin/box-claude /usr/local/bin/box-codex
rm -f "$dir/ca.pem" "$dir/claude.env" "$dir/codex.env"
if [ "$HB_CLAUDE" = false ] && [ "$HB_CODEX" = false ]; then
    rmdir "$dir" 2>/dev/null || true
    exit 0
fi
install -d -m 0755 "$dir"
printf '%s\n' "$HB_AGENT_CA" > "$dir/ca.pem"

if [ "$HB_CLAUDE" = true ]; then
    printf '%s %s # homebox-agent-proxy\n' "$HB_CLAUDE_IP" "$HB_CLAUDE_HOST" >> /etc/hosts
    printf 'ANTHROPIC_BASE_URL=https://%s\nCLAUDE_CODE_OAUTH_TOKEN=%s\n' "$HB_CLAUDE_HOST" "$HB_AGENT_PLACEHOLDER" > "$dir/claude.env"
    cat > /usr/local/bin/box-claude <<'SCRIPT'
#!/bin/sh
set -eu
unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN
. /etc/homebox-agent-proxy/claude.env
export ANTHROPIC_BASE_URL CLAUDE_CODE_OAUTH_TOKEN
export CLAUDE_CONFIG_DIR="$HOME/.local/state/homebox-claude"
export NODE_EXTRA_CA_CERTS=/etc/homebox-agent-proxy/ca.pem
export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
exec claude "$@"
SCRIPT
    chmod 0755 /usr/local/bin/box-claude
fi

if [ "$HB_CODEX" = true ]; then
    printf '%s %s # homebox-agent-proxy\n' "$HB_CODEX_IP" "$HB_CODEX_HOST" >> /etc/hosts
    printf 'HB_CODEX_HOST=%s\nHB_AGENT_PLACEHOLDER=%s\n' "$HB_CODEX_HOST" "$HB_AGENT_PLACEHOLDER" > "$dir/codex.env"
    cat > /usr/local/bin/box-codex <<'SCRIPT'
#!/bin/sh
set -eu
unset OPENAI_API_KEY CODEX_API_KEY CODEX_ACCESS_TOKEN
. /etc/homebox-agent-proxy/codex.env
export CODEX_HOME="$HOME/.local/state/homebox-codex"
export CODEX_CA_CERTIFICATE=/etc/homebox-agent-proxy/ca.pem
export SSL_CERT_FILE="$CODEX_CA_CERTIFICATE"
umask 077
mkdir -p "$CODEX_HOME"
# Keep the native Codex directory and any native sign-in outside this profile.
fixture_id=header.eyJodHRwczovL2FwaS5vcGVuYWkuY29tL2F1dGgiOnsiY2hhdGdwdF9wbGFuX3R5cGUiOiJwbHVzIn19.fixture
temporary=$(mktemp "$CODEX_HOME/.placeholder-XXXXXX")
trap 'rm -f "$temporary"' EXIT
printf '{"auth_mode":"chatgpt","tokens":{"id_token":"%s","access_token":"%s","refresh_token":"%s","account_id":"homebox-placeholder"},"last_refresh":"%s"}\n' \
    "$fixture_id" "$HB_AGENT_PLACEHOLDER" "$HB_AGENT_PLACEHOLDER" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$temporary"
mv "$temporary" "$CODEX_HOME/auth.json"
exec codex \
    -c 'forced_login_method="chatgpt"' \
    -c 'cli_auth_credentials_store="file"' \
    -c 'model_provider="homebox"' \
    -c "chatgpt_base_url=\"https://$HB_CODEX_HOST/backend-api/\"" \
    -c 'model_providers.homebox.name="Homebox"' \
    -c "model_providers.homebox.base_url=\"https://$HB_CODEX_HOST/backend-api/codex\"" \
    -c 'model_providers.homebox.wire_api="responses"' \
    -c 'model_providers.homebox.requires_openai_auth=true' \
    -c 'model_providers.homebox.supports_websockets=false' "$@"
SCRIPT
    chmod 0755 /usr/local/bin/box-codex
fi
