#!/bin/bash
# Test script for mktdp

set -e

API_URL="${API_URL:-http://127.0.0.1:8080}"
USERNAME="${USERNAME:-testuser}"
FINGER="${FINGER:-right-index-finger}"

echo "=== Fingerprint Adapter Test Suite ==="
echo "API URL: $API_URL"
echo "Test User: $USERNAME"
echo "Test Finger: $FINGER"
echo ""

# Test 1: Health check
echo "Test 1: Health Check"
curl -s "$API_URL/health" | jq .
echo ""

# Test 2: Device status
echo "Test 2: Device Status"
curl -s "$API_URL/api/v1/status" | jq .
echo ""

# Test 3: Device info
echo "Test 3: Device Information"
curl -s "$API_URL/api/v1/device/info" | jq .
echo ""

# Test 4: List enrolled fingers (may be empty)
echo "Test 4: List Enrolled Fingers"
curl -s "$API_URL/api/v1/fingers/$USERNAME" | jq .
echo ""

# Test 5: Enrollment (requires manual interaction)
echo "Test 5: Start Enrollment (requires fingerprint scanner)"
echo "Note: This will stream progress. Press Ctrl+C to stop."
echo "Starting in 3 seconds..."
sleep 3

curl -N -X POST "$API_URL/api/v1/enroll" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"$USERNAME\",\"finger\":\"$FINGER\"}" \
  2>/dev/null | while IFS= read -r line; do
    if [[ $line == data:* ]]; then
      echo "$line" | sed 's/^data: //' | jq -c .
    fi
  done

echo ""

# Test 6: List fingers again (should show enrolled finger)
echo "Test 6: Verify Enrollment"
curl -s "$API_URL/api/v1/fingers/$USERNAME" | jq .
echo ""

# Test 7: Verification (requires manual interaction)
echo "Test 7: Verify Fingerprint"
echo "Place enrolled finger on scanner..."
sleep 2

curl -N -X POST "$API_URL/api/v1/verify" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"$USERNAME\"}" \
  2>/dev/null | while IFS= read -r line; do
    if [[ $line == data:* ]]; then
      echo "$line" | sed 's/^data: //' | jq -c .
    fi
  done

echo ""

# Test 8: Delete enrolled finger
echo "Test 8: Delete Enrolled Finger"
read -p "Delete enrolled fingerprint? (y/N): " -n 1 -r
echo
if [[ $REPLY =~ ^[Yy]$ ]]; then
  curl -s -X DELETE "$API_URL/api/v1/fingers/$USERNAME/$FINGER" | jq .
  echo "Deleted."
fi

echo ""
echo "=== Tests Complete ==="
