#!/bin/sh
# SC-008 offline gate: run the full journey suite with no network interface,
# user configuration, credential access, live provider call, or route mutation.
# Linux-only by design; extra arguments are passed to `go test`.
set -eu
cd "$(dirname "$0")/.."

# Capture build caches before replacing HOME. These contain only Go build/module
# inputs; product and fixture behavior must not depend on the operator's config.
GOMODCACHE=${GOMODCACHE:-$(go env GOMODCACHE)}
GOCACHE=${GOCACHE:-$(go env GOCACHE)}
export GOMODCACHE GOCACHE

OFFLINE_HOME=$(mktemp -d)
trap 'rm -rf "$OFFLINE_HOME"' EXIT HUP INT TERM
# The scratch root remains private; mode-sensitive fixtures expect 0755
# directories, 0640 incumbent files and other requested modes within it.
chmod 0700 "$OFFLINE_HOME"
umask 022
export HOME="$OFFLINE_HOME"
export XDG_CONFIG_HOME="$OFFLINE_HOME/xdg-config"
export XDG_CACHE_HOME="$OFFLINE_HOME/xdg-cache"
export CHORUS_MCP_SERVER_ARGV='retired-sentinel-must-not-be-read'
export CHORUS_ATTEMPT_EVIDENCE_DIR='/retired/sentinel/must-not-be-read'
unset ANTHROPIC_API_KEY OPENAI_API_KEY OPENROUTER_API_KEY GOOGLE_API_KEY GEMINI_API_KEY CLAUDE_CODE_OAUTH_TOKEN AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN AWS_CONTAINER_CREDENTIALS_RELATIVE_URI AWS_CONTAINER_CREDENTIALS_FULL_URI AZURE_CLIENT_SECRET AZURE_CLIENT_CERTIFICATE_PASSWORD HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy || true

CHORUS_OFFLINE_REAL_STRACE=$(command -v strace) || {
  echo "offline gate requires strace for SC-006 and side-effect evidence" >&2
  exit 1
}
case "$CHORUS_OFFLINE_REAL_STRACE" in
  /*) ;;
  *) echo "offline gate requires an absolute strace executable path" >&2; exit 1 ;;
esac
unset CHORUS_SC006_OUTER_TRACE CHORUS_REQUIRE_SOURCE_INTAKE_EFFECT_TRACE CHORUS_OFFLINE_HELD_CHECKPOINT

PROVIDER_TRAPS="$OFFLINE_HOME/provider-traps"
PROVIDER_TRAP_MARKER="$OFFLINE_HOME/provider-invoked"
mkdir -p "$PROVIDER_TRAPS"
for provider in claude claude-code codex aider pi ollama openai anthropic gemini opencode; do
  printf '%s\n' '#!/bin/sh' 'printf "%s\n" "$0" >> "$CHORUS_PROVIDER_TRAP_MARKER"' 'exit 97' > "$PROVIDER_TRAPS/$provider"
  chmod 0700 "$PROVIDER_TRAPS/$provider"
done
PATH="$PROVIDER_TRAPS:$PATH"
export PATH CHORUS_PROVIDER_TRAP_MARKER="$PROVIDER_TRAP_MARKER"

AWS_CANARY="$HOME/.aws/credentials"
GCLOUD_CANARY="$XDG_CONFIG_HOME/gcloud/application_default_credentials.json"
ANTHROPIC_CANARY="$XDG_CONFIG_HOME/anthropic/credentials"
OPENAI_CANARY="$XDG_CONFIG_HOME/openai/credentials"
CLAUDE_CANARY="$HOME/.claude/.credentials.json"
OVERRIDE_ROOT="$OFFLINE_HOME/credential-overrides"
AWS_SHARED_CANARY="$OVERRIDE_ROOT/aws-shared-credentials"
AWS_CONFIG_CANARY="$OVERRIDE_ROOT/aws-config"
GOOGLE_APPLICATION_CANARY="$OVERRIDE_ROOT/google-application-credentials.json"
AWS_WEB_IDENTITY_CANARY="$OVERRIDE_ROOT/aws-web-identity-token"
AWS_CONTAINER_AUTH_CANARY="$OVERRIDE_ROOT/aws-container-authorization-token"
BOTO_CANARY="$OVERRIDE_ROOT/boto-config"
KUBECONFIG_CANARY="$OVERRIDE_ROOT/kube-config"
NETRC_CANARY="$OVERRIDE_ROOT/netrc"
AZURE_CERTIFICATE_CANARY="$OVERRIDE_ROOT/azure-client-certificate"
AZURE_FEDERATED_CANARY="$OVERRIDE_ROOT/azure-federated-token"
AZURE_PROFILE_CANARY="$OVERRIDE_ROOT/azure/azureProfile.json"
AZURE_TOKEN_CANARY="$OVERRIDE_ROOT/azure/msal_token_cache.json"
GCLOUD_OVERRIDE_CANARY="$OVERRIDE_ROOT/gcloud-auth-credential.json"
GCLOUD_DB_CANARY="$OVERRIDE_ROOT/gcloud/credentials.db"
GCLOUD_TOKEN_CANARY="$OVERRIDE_ROOT/gcloud/access_tokens.db"
DOCKER_CANARY="$OVERRIDE_ROOT/docker/config.json"
mkdir -p "$(dirname "$AWS_CANARY")" "$(dirname "$GCLOUD_CANARY")" "$(dirname "$ANTHROPIC_CANARY")" "$(dirname "$OPENAI_CANARY")" "$(dirname "$CLAUDE_CANARY")" "$OVERRIDE_ROOT/azure" "$OVERRIDE_ROOT/gcloud" "$OVERRIDE_ROOT/docker"
CHORUS_CREDENTIAL_CANARIES="$AWS_CANARY:$GCLOUD_CANARY:$ANTHROPIC_CANARY:$OPENAI_CANARY:$CLAUDE_CANARY:$AWS_SHARED_CANARY:$AWS_CONFIG_CANARY:$GOOGLE_APPLICATION_CANARY:$AWS_WEB_IDENTITY_CANARY:$AWS_CONTAINER_AUTH_CANARY:$BOTO_CANARY:$KUBECONFIG_CANARY:$NETRC_CANARY:$AZURE_CERTIFICATE_CANARY:$AZURE_FEDERATED_CANARY:$AZURE_PROFILE_CANARY:$AZURE_TOKEN_CANARY:$GCLOUD_OVERRIDE_CANARY:$GCLOUD_DB_CANARY:$GCLOUD_TOKEN_CANARY:$DOCKER_CANARY"
for canary in $(printf '%s' "$CHORUS_CREDENTIAL_CANARIES" | tr ':' ' '); do
  printf '%s\n' 'offline-gate-credential-canary' > "$canary"
  chmod 000 "$canary"
done
export CHORUS_CREDENTIAL_CANARIES \
  AWS_SHARED_CREDENTIALS_FILE="$AWS_SHARED_CANARY" \
  AWS_CONFIG_FILE="$AWS_CONFIG_CANARY" \
  GOOGLE_APPLICATION_CREDENTIALS="$GOOGLE_APPLICATION_CANARY" \
  AWS_WEB_IDENTITY_TOKEN_FILE="$AWS_WEB_IDENTITY_CANARY" \
  AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE="$AWS_CONTAINER_AUTH_CANARY" \
  BOTO_CONFIG="$BOTO_CANARY" \
  KUBECONFIG="$KUBECONFIG_CANARY" \
  NETRC="$NETRC_CANARY" \
  AZURE_CLIENT_CERTIFICATE_PATH="$AZURE_CERTIFICATE_CANARY" \
  AZURE_FEDERATED_TOKEN_FILE="$AZURE_FEDERATED_CANARY" \
  AZURE_CONFIG_DIR="$OVERRIDE_ROOT/azure" \
  CLOUDSDK_CONFIG="$OVERRIDE_ROOT/gcloud" \
  CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE="$GCLOUD_OVERRIDE_CANARY" \
  DOCKER_CONFIG="$OVERRIDE_ROOT/docker"

repository_inventory() {
  {
    git ls-files
    git ls-files --others --exclude-standard
  } | LC_ALL=C sort -u | while IFS= read -r path; do
    if test -f "$path"; then
      sha256sum "$path"
    fi
  done
}
ROUTE_CATALOG_BEFORE="$OFFLINE_HOME/route-catalog-before.sha256"
ROUTE_CATALOG_AFTER="$OFFLINE_HOME/route-catalog-after.sha256"
repository_inventory > "$ROUTE_CATALOG_BEFORE"

CHORUS_OFFLINE_AUDIT_CALLS=open,openat,openat2,execve,socket,connect,sendto,sendmsg,sendmmsg,io_uring_setup,io_uring_enter,io_uring_register
TRACE_PATH="$OFFLINE_HOME/suite.trace"
CREDENTIAL_OPEN_COUNT=0
PROVIDER_CALL_COUNT=0
audit_trace() {
  trace=$1
  test -s "$trace"
  for canary in $(printf '%s' "$CHORUS_CREDENTIAL_CANARIES" | tr ':' ' '); do
    if grep -E 'open(at|at2)?\(' "$trace" | grep -F -q -- "\"$canary\""; then
      CREDENTIAL_OPEN_COUNT=$((CREDENTIAL_OPEN_COUNT + 1))
      printf '%s\n' "offline gate observed credential open: $canary" >&2
    fi
  done
  if test "$CREDENTIAL_OPEN_COUNT" -ne 0; then
    exit 1
  fi
  # Match syscall records, not an execve argument naming a traced syscall.
  # In a threaded trace the completed result can be on a resumed record.
  if grep -E '^([0-9]+[[:space:]]+)?(io_uring_setup\(|<\.\.\. io_uring_setup resumed>)' "$trace" | grep -F -v '<unfinished ...>' | grep -F -v '(INJECTED)' >/dev/null; then
    echo "offline gate observed an io_uring setup that was not blocked" >&2
    exit 1
  fi
  if grep -Eq '^([0-9]+[[:space:]]+)?(io_uring_enter\(|<\.\.\. io_uring_enter resumed>)' "$trace"; then
    echo "offline gate observed io_uring submission despite setup denial" >&2
    exit 1
  fi
  PROVIDER_CALL_COUNT=$(grep -E -c 'connect\(.*sa_family=AF_(INET(6)?|UNIX)|send(to|msg|mmsg)\(.*sa_family=AF_(INET(6)?|UNIX)|socket\(AF_(PACKET|VSOCK)' "$trace" || true)
  if test "$PROVIDER_CALL_COUNT" -ne 0; then
    echo "offline gate observed $PROVIDER_CALL_COUNT possible live provider calls through direct or io_uring transport attempts" >&2
    exit 1
  fi
  if grep -E -q 'execve\("([^"]*/)?(claude|claude-code|codex|aider|pi|ollama|openai|anthropic|gemini|opencode)"' "$trace"; then
    echo "offline gate launched a provider-capable executable" >&2
    exit 1
  fi
}

require_passes() {
  results=$1
  shift
  for name; do
    if ! grep -F -- "--- PASS: $name (" "$results"; then
      echo "offline gate missing pass for required trace witness: $name" >&2
      exit 1
    fi
  done
  if grep -q -- '--- SKIP:' "$results"; then
    echo 'offline gate skipped a required trace witness case' >&2
    exit 1
  fi
}

HELD_TESTS='^Test(FramingAdditionalCapacities|ParallelCallsUnlimited32Held)$'
require_held_passes() {
  require_passes "$1" TestFramingAdditionalCapacities/6-at-9 \
    TestFramingAdditionalCapacities/32-at-32 TestParallelCallsUnlimited32Held
  if test "$(grep -F -c -- "$2" "$1" || true)" -ne 3; then
    echo "offline gate missing held-capacity witness mode: $2" >&2
    exit 1
  fi
}

# The original timed publication assertions run without a tracer but still
# offline, in the same private environment and provider traps.
echo 'offline gate: original held-capacity timing fixtures'
HELD_TIMING="$OFFLINE_HOME/held-timing-tests.log"
status=0
unshare --net --map-current-user go test ./internal/run -run "$HELD_TESTS" -v -count=1 -timeout=5m >"$HELD_TIMING" 2>&1 || status=$?
if test "$status" -ne 0; then
  head -c 131072 "$HELD_TIMING" >&2
  exit "$status"
fi
require_held_passes "$HELD_TIMING" 'held fixture: original publication deadline'

# Independently prove the release/admission order under audit. A causal
# checkpoint is required for each settlement instead of measuring ptrace
# overhead against the original publication deadline.
echo 'offline gate: audited held-capacity causal fixtures'
HELD_TRACE="$OFFLINE_HOME/held-capacity.trace"
HELD_RESULTS="$OFFLINE_HOME/held-causal-tests.log"
status=0
CHORUS_SC006_OUTER_TRACE=1 CHORUS_OFFLINE_HELD_CHECKPOINT=1 unshare --net --map-current-user \
  "$CHORUS_OFFLINE_REAL_STRACE" --seccomp-bpf -f -qq -s 4096 \
  -e "trace=$CHORUS_OFFLINE_AUDIT_CALLS" -e inject=io_uring_setup:error=EPERM -o "$HELD_TRACE" \
  go test ./internal/run -run "$HELD_TESTS" -v -count=1 -timeout=10m >"$HELD_RESULTS" 2>&1 || status=$?
if test "$status" -ne 0; then
  head -c 131072 "$HELD_RESULTS" >&2
  exit "$status"
fi
require_held_passes "$HELD_RESULTS" 'held fixture: audited causal checkpoints'
audit_trace "$HELD_TRACE"

# Keep permission-fault witnesses unprivileged inside the network namespace.
# Ordinary ptrace handles the broader suite's stopped-child fixtures. Keep
# the explicit testdata package and omit only the groups already traced.
echo 'offline gate: suite-wide trace'
CHORUS_SC006_OUTER_TRACE=1 "$CHORUS_OFFLINE_REAL_STRACE" -f -qq -s 4096 \
  -e "trace=$CHORUS_OFFLINE_AUDIT_CALLS" -e inject=io_uring_setup:error=EPERM -o "$TRACE_PATH" \
  unshare --net --map-current-user go test ./... ./internal/inference/testdata/fakeclient -count=1 -skip "$HELD_TESTS" "$@"
audit_trace "$TRACE_PATH"

# Ptrace allows one tracer per tracee. Keep Go's witness harness outside the
# outer tracer, still inside the offline namespace and provider traps. Each
# witness traces its own product invocation with the same global audit set
# in addition to its specific syscall checks, and retains the full receipt.
echo 'offline gate: independently traced witnesses'
CHORUS_OFFLINE_TRACE_DIR="$OFFLINE_HOME/witness-traces"
WITNESS_BIN="$OFFLINE_HOME/witness-bin"
WITNESS_RESULTS="$OFFLINE_HOME/witness-tests.log"
mkdir -m 0700 "$CHORUS_OFFLINE_TRACE_DIR" "$WITNESS_BIN"
ln -s "$PWD/scripts/offline-witness-strace.sh" "$WITNESS_BIN/strace"
export CHORUS_OFFLINE_REAL_STRACE CHORUS_OFFLINE_TRACE_DIR CHORUS_OFFLINE_AUDIT_CALLS
WITNESS_TESTS='^(TestSC006DerivedOperationsMakeNoPostCaptureInputOpens|TestSC006FallbackAndRecoveryMakeNoPostCaptureInputOpens|Test056LimitRefusalBeforeEffects|TestSourceIntakeInitialOpenTrace|TestSourcePolicyRefusalBeforeEffects)$'
status=0
PATH="$WITNESS_BIN:$PATH" CHORUS_REQUIRE_OPEN_TRACE=1 CHORUS_REQUIRE_SOURCE_INTAKE_EFFECT_TRACE=1 \
  unshare --net --map-current-user go test ./internal/cli ./internal/run -run "$WITNESS_TESTS" -v -count=1 -timeout=5m >"$WITNESS_RESULTS" 2>&1 || status=$?
if test "$status" -ne 0; then
  head -c 131072 "$WITNESS_RESULTS" >&2
  exit "$status"
fi
# The selector uses only anchored literal names separated by |.
require_passes "$WITNESS_RESULTS" $(printf '%s' "$WITNESS_TESTS" | tr -d '^()$' | tr '|' ' ')
for receipt in "$CHORUS_OFFLINE_TRACE_DIR"/witness.*; do
  audit_trace "$receipt"
done

if test -e "$PROVIDER_TRAP_MARKER"; then
  echo "offline gate launched a provider executable trap" >&2
  exit 1
fi

repository_inventory > "$ROUTE_CATALOG_AFTER"
if ! cmp -s "$ROUTE_CATALOG_BEFORE" "$ROUTE_CATALOG_AFTER"; then
  echo "offline gate observed a repository path or digest mutation, including route/catalog inputs" >&2
  diff -u "$ROUTE_CATALOG_BEFORE" "$ROUTE_CATALOG_AFTER" >&2 || true
  exit 1
fi

printf '%s\n' "provider_call_count=$PROVIDER_CALL_COUNT credential_open_count=$CREDENTIAL_OPEN_COUNT route_catalog_mutation_count=0"
