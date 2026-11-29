#!/bin/sh
set -eu

ca=/usr/local/share/ca-certificates/homebox-github.crt
config=/etc/homebox-github.gitconfig
helper=/usr/local/libexec/homebox-github-credential
placeholder="GH_TOKEN=$HOMEBOX_GITHUB_PLACEHOLDER"

if [ -n "${HOMEBOX_GITHUB_CA:-}" ]; then
    if ! command -v gh >/dev/null 2>&1; then
        apt-get update
        apt-get install -y gh
    fi
    if ! printf '%s\n' "$HOMEBOX_GITHUB_CA" | cmp -s - "$ca"; then
        printf '%s\n' "$HOMEBOX_GITHUB_CA" > "$ca"
        update-ca-certificates
    fi
    install -d /usr/local/libexec
    {
        # shellcheck disable=SC2016
        printf '%s\n' '#!/bin/sh' '[ "$1" = get ] || exit 0'
        printf "printf '%%s\\\\n' 'username=x-access-token' 'password=%s'\n" "$HOMEBOX_GITHUB_PLACEHOLDER"
    } > "$helper"
    chmod 0755 "$helper"
    git config --file "$config" --replace-all credential.https://github.com.helper "$helper"
    if ! git config --system --get-all include.path | grep -Fxq "$config"; then
        git config --system --add include.path "$config"
    fi
else
    if [ -f "$ca" ]; then
        rm "$ca"
        update-ca-certificates --fresh
    fi
    if git config --system --get-all include.path | grep -Fxq "$config"; then
        git config --system --fixed-value --unset-all include.path "$config"
    fi
    rm -f "$helper" "$config"
fi

# These files may be bind-mounted. Keep their existing inode.
temp=$(mktemp)
trap 'rm -f "$temp"' EXIT HUP INT TERM
sed '/ # homebox-github-proxy$/d' /etc/hosts > "$temp"
if [ -n "${HOMEBOX_GITHUB_CA:-}" ]; then
    printf '%s github.com # homebox-github-proxy\n%s api.github.com # homebox-github-proxy\n' \
        "$HOMEBOX_GIT_IP" "$HOMEBOX_API_IP" >> "$temp"
fi
cat "$temp" > /etc/hosts

touch /etc/environment
awk -v managed="$placeholder" '$0 != managed' /etc/environment > "$temp"
if [ -n "${HOMEBOX_GITHUB_CA:-}" ]; then
    printf '%s\n' "$placeholder" >> "$temp"
fi
cat "$temp" > /etc/environment
