#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
real_home="${HOME}"
tmp_home="$(mktemp -d -t agq-demo-home-XXXXXX)"
server_pid=""

cleanup() {
  if [[ -n "${server_pid}" ]]; then
    kill "${server_pid}" >/dev/null 2>&1 || true
    wait "${server_pid}" >/dev/null 2>&1 || true
  fi
  rm -rf "${tmp_home}" || true
}
trap cleanup EXIT

token_dir="${tmp_home}/.cli-proxy-api"
mkdir -p "${token_dir}"

cat >"${token_dir}/antigravity_token_demo_at_example_dot_test.json" <<'EOF'
{
  "access_token": "demo_access_token",
  "refresh_token": "demo_refresh_token",
  "expired": "2100-01-01T00:00:00Z",
  "expires_in": 3599,
  "type": "antigravity",
  "email": "demo@example.test"
}
EOF

server_port="${AGQ_DEMO_PORT:-18090}"
server_delay_ms="${AGQ_DEMO_DELAY_MS:-200}"
python3 "${repo_root}/scripts/mock-quota-server.py" --host "127.0.0.1" --port "${server_port}" --delay-ms "${server_delay_ms}" >/dev/null 2>&1 &
server_pid="$!"

demo_bin="${tmp_home}/agq-demo"
(
  cd "${repo_root}"
  go build -o "${demo_bin}" ./cmd/agq
)

echo "Demo environment ready"
echo "HOME=${tmp_home}"
echo "AGQ_API_URL=http://127.0.0.1:${server_port}/v1internal:fetchAvailableModels"
echo "AGQ_QUOTA_SUMMARY_URL=http://127.0.0.1:${server_port}/v1internal:retrieveUserQuotaSummary"
echo

env \
  HOME="${tmp_home}" \
  AGQ_CONFIG_HOME="${tmp_home}/.config" \
  AGQ_API_URL="http://127.0.0.1:${server_port}/v1internal:fetchAvailableModels" \
  AGQ_QUOTA_SUMMARY_URL="http://127.0.0.1:${server_port}/v1internal:retrieveUserQuotaSummary" \
  PATH="${real_home}/.local/bin:${real_home}/go/bin:${PATH}" \
  "${demo_bin}"
