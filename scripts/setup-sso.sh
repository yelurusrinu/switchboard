#!/usr/bin/env bash
#
# Finish the Work Manager identity setup, once the Google OAuth client exists.
#
#   GOOGLE_CLIENT_ID=... GOOGLE_CLIENT_SECRET=... scripts/setup-sso.sh
#
# Creates, in this order, because each step needs the one before it:
#
#   the Google identity provider on the pool
#   an app client wired to that provider
#
# The pool and its hosted-UI domain already exist; they had to, because the
# Google client's redirect URI is the Cognito domain, so that half is created
# first and by hand.
#
# Idempotent. Re-running updates rather than duplicating, which matters because
# the failure mode of a half-finished identity setup is a second app client
# nobody can tell from the first.
#
# The client secret is read from the environment and never written to disk by
# this script. It is printed once at the end, for you to put wherever the
# server reads its environment from.
set -euo pipefail

profile="${AWS_PROFILE_OVERRIDE:-prod_admin}"
region="ap-south-1"
pool="${JCM_POOL_ID:-ap-south-1_vb4tpXWRg}"
domain="${JCM_POOL_DOMAIN:-equal-work-manager}"
# Where the Manager itself will run. The app client exact-matches this, and so
# does the server's own JCM_SSO_REDIRECT_URL: a mismatch between the two is the
# single most common way this ends in an error page.
callback="${JCM_CALLBACK:-https://manager.dev.equal.in/api/v1/auth/sso/callback}"
client_name="${JCM_CLIENT_NAME:-work-manager}"

if [ -z "${GOOGLE_CLIENT_ID:-}" ] || [ -z "${GOOGLE_CLIENT_SECRET:-}" ]; then
  echo "GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET are required." >&2
  echo "Create the OAuth client first; see docs/DEPLOYMENT.md." >&2
  exit 2
fi

aws_() { aws "$@" --profile "$profile" --region "$region"; }

echo "==> Google identity provider on $pool"
# The attribute mapping is what turns Google's profile into the claims the
# Manager reads. `email` is the one that matters: the domain allowlist is
# checked against it, and username is mapped to `sub` so an account is keyed to
# the identity rather than to an address that can be reassigned.
provider_details="client_id=${GOOGLE_CLIENT_ID},client_secret=${GOOGLE_CLIENT_SECRET},authorize_scopes=openid email profile"
if aws_ cognito-idp describe-identity-provider \
      --user-pool-id "$pool" --provider-name Google >/dev/null 2>&1; then
  aws_ cognito-idp update-identity-provider \
    --user-pool-id "$pool" \
    --provider-name Google \
    --provider-details "$provider_details" \
    --attribute-mapping 'email=email,username=sub,given_name=given_name,family_name=family_name,email_verified=email_verified' \
    >/dev/null
  echo "    updated"
else
  aws_ cognito-idp create-identity-provider \
    --user-pool-id "$pool" \
    --provider-name Google \
    --provider-type Google \
    --provider-details "$provider_details" \
    --attribute-mapping 'email=email,username=sub,given_name=given_name,family_name=family_name,email_verified=email_verified' \
    >/dev/null
  echo "    created"
fi

echo "==> app client '$client_name'"
existing="$(aws_ cognito-idp list-user-pool-clients --user-pool-id "$pool" --max-results 60 \
  --query "UserPoolClients[?ClientName=='$client_name'].ClientId" --output text)"

if [ -n "$existing" ] && [ "$existing" != "None" ]; then
  aws_ cognito-idp update-user-pool-client \
    --user-pool-id "$pool" --client-id "$existing" \
    --client-name "$client_name" \
    --callback-urls "$callback" \
    --allowed-o-auth-flows code \
    --allowed-o-auth-scopes openid email profile \
    --allowed-o-auth-flows-user-pool-client \
    --supported-identity-providers Google \
    >/dev/null
  client_id="$existing"
  echo "    updated $client_id"
else
  client_id="$(aws_ cognito-idp create-user-pool-client \
    --user-pool-id "$pool" \
    --client-name "$client_name" \
    --generate-secret \
    --callback-urls "$callback" \
    --allowed-o-auth-flows code \
    --allowed-o-auth-scopes openid email profile \
    --allowed-o-auth-flows-user-pool-client \
    --supported-identity-providers Google \
    --query 'UserPoolClient.ClientId' --output text)"
  echo "    created $client_id"
fi

secret="$(aws_ cognito-idp describe-user-pool-client \
  --user-pool-id "$pool" --client-id "$client_id" \
  --query 'UserPoolClient.ClientSecret' --output text)"

cat <<EOF

==> Set these where the server reads its environment

export JCM_SSO_ISSUER=https://cognito-idp.${region}.amazonaws.com/${pool}
export JCM_SSO_DOMAIN=${domain}.auth.${region}.amazoncognito.com
export JCM_SSO_CLIENT_ID=${client_id}
export JCM_SSO_CLIENT_SECRET=${secret}
export JCM_SSO_REDIRECT_URL=${callback}
export JCM_SSO_ALLOWED_DOMAINS=equal.in

The redirect URL above and the app client's callback are the same string on
purpose. Cognito exact-matches it, and the Manager refuses to start if it is
not https off localhost, because the bearer token comes back through it.

Never put these in the repository, in a build script, or in a flag: a flag
value is visible to every user on the box through \`ps\`. The native app carries
none of it, and a test greps the built binary to keep that true.
EOF
