#!/usr/bin/env bash
#
# Housekeeping checks against the running Manager and its real database.
#
#   bash web/scripts/verify-housekeeping.sh      (from anywhere)
#
# These cover the things a tidy-up can quietly get wrong, and one of them is a
# lockout: the API used to allow deleting the last administrator, which leaves
# an install nobody can manage. That rule now lives in store.DeleteUser, and
# this exercises it against the running server rather than reading the code.
#
# Written after the cleanup it describes, so the first run was also the first
# time the earlier work was checked end to end.

cd "$(dirname "$0")/../.." || exit 1

DB="$HOME/Library/Application Support/jcode-manager/manager.db"
PORT=$(defaults read work.equal.manager ServerPort 2>/dev/null)
API="http://127.0.0.1:${PORT}/api/v1"

pass=0; fail=0
ck() {
  if [ "$2" = "$3" ]; then
    echo "PASS  $1  ($2)"; pass=$((pass+1))
  else
    echo "FAIL  $1  (got '$2', want '$3')"; fail=$((fail+1))
  fi
}

# --- the database survived the cleanup intact ---
ck "database integrity" "$(sqlite3 "$DB" 'pragma integrity_check;')" "ok"
ck "no orphaned rows" "$(sqlite3 "$DB" 'pragma foreign_key_check;' | wc -l | tr -d ' ')" "0"

# --- no test accounts left ---
# Matched on the address, which is what the browser checks generate. A real
# person's account is not at test.local or example.com.
leftover=$(sqlite3 "$DB" "select count(*) from users where email like '%@test.local' or email like '%@example.com';")
ck "no generated test accounts remain" "$leftover" "0"

# --- and at least one administrator, who cannot be removed ---
admins=$(sqlite3 "$DB" "select count(*) from users where role='admin';")
[ "$admins" -ge 1 ] && ck "at least one administrator exists" "yes" "yes" \
                    || ck "at least one administrator exists" "no" "yes"

if [ "$admins" = "1" ]; then
  # The lockout case, exercised for real: deleting the only admin must fail
  # and must leave the account in place.
  id=$(sqlite3 "$DB" "select id from users where role='admin';")
  before=$(sqlite3 "$DB" "select count(*) from users;")
  code=$(curl -s -o /tmp/hk-del.json -w '%{http_code}' -X DELETE "$API/users/$id")
  after=$(sqlite3 "$DB" "select count(*) from users;")
  ck "deleting the only admin is refused" "$code" "400"
  ck "  and the account is still there" "$after" "$before"
  rm -f /tmp/hk-del.json
fi

# --- an endpoint that does not exist says so ---
# The SPA fallback used to answer these 200 with HTML, so a client checking the
# status code read a no-op as success. That is how sessions leaked.
for method in GET POST PUT PATCH DELETE; do
  code=$(curl -s -o /dev/null -w '%{http_code}' -X "$method" "$API/definitely/not/a/route")
  ck "$method on an unknown route is 404" "$code" "404"
done
ctype=$(curl -s -o /dev/null -w '%{content_type}' -X DELETE "$API/definitely/not/a/route")
case "$ctype" in *json*) ck "  and answers JSON, not the app" "json" "json";;
                 *) ck "  and answers JSON, not the app" "$ctype" "json";; esac

# --- while the app itself still loads ---
for path in / /s/any-session-id /settings /settings/people; do
  code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${PORT}${path}")
  ck "the app still serves $path" "$code" "200"
done

echo
echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
