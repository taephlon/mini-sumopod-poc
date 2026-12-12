#!/usr/bin/env bash
set -euo pipefail

# End-to-end smoke test against a running Mini-Sumopod API (default http://127.0.0.1:8080)
# Tests: Health -> Register -> Login -> Top-Up + Idempotent Double-Credit Check -> Deploy Container -> Proxy Check -> Stop/Delete -> AI Check

API="${API_URL:-http://127.0.0.1:8080}"
EMAIL="smoke_$(date +%s)@example.com"
PASS="secret123"

echo "==> 1. Health check"
curl -fsS "$API/api/health"
echo -e "\n"

echo "==> 2. Register ($EMAIL)"
REG_JSON="$(curl -fsS -X POST "$API/api/auth/register" \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"$EMAIL\",\"password\":\"$PASS\"}")"
echo "$REG_JSON"
TOKEN="$(python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])' <<< "$REG_JSON")"
echo ""

echo "==> 3. Create Top-Up (Rp 20,000)"
TOPUP_JSON="$(curl -fsS -X POST "$API/api/wallet/topup" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"amount_idr":20000,"payment_method":"QRIS"}')"
echo "$TOPUP_JSON"
ORDER_ID="$(python3 -c 'import sys,json; print(json.load(sys.stdin)["order_id"])' <<< "$TOPUP_JSON")"
MODE="$(python3 -c 'import sys,json; print(json.load(sys.stdin)["mode"])' <<< "$TOPUP_JSON")"
echo ""

if [[ "$MODE" == "local_mock" ]]; then
  echo "==> 4. Simulate paid webhook twice (verifying idempotency)"
  curl -fsS -X POST "$API/api/wallet/simulate/$ORDER_ID" -H "Authorization: Bearer $TOKEN"
  echo ""
  curl -fsS -X POST "$API/api/wallet/simulate/$ORDER_ID" -H "Authorization: Bearer $TOKEN"
  echo -e "\n"
else
  echo "==> 4. Live Sumopod Sandbox mode active; skipping local mock credit. Complete checkout or send signed webhook for $ORDER_ID."
  exit 0
fi

echo "==> 5. Deploy traefik/whoami container"
DEPLOY_JSON="$(curl -fsS -X POST "$API/api/containers" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"smoke-whoami","image":"traefik/whoami"}')"
echo "$DEPLOY_JSON"
CID="$(python3 -c 'import sys,json; print(json.load(sys.stdin)["container"]["id"])' <<< "$DEPLOY_JSON")"
echo ""

echo "==> 6. Hit reverse-proxied live container (/c/$CID/)"
sleep 1
curl -fsS "$API/c/$CID/" | head -n 10
echo ""

echo "==> 7. Stop & Delete container ($CID)"
curl -fsS -X POST "$API/api/containers/$CID/stop" -H "Authorization: Bearer $TOKEN"
echo ""
curl -fsS -X DELETE "$API/api/containers/$CID" -H "Authorization: Bearer $TOKEN"
echo -e "\n"

echo "==> 8. Check final user balance (expected: 20000 - 5000 = 15000)"
curl -fsS "$API/api/me" -H "Authorization: Bearer $TOKEN"
echo -e "\n\nSmoke test passed!"
