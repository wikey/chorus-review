#!/bin/sh
# Invoked as strace by the offline gate's nested-witness phase only. The
# witness keeps its own narrower assertions; the gate audits the same trace.
set -eu
: "${CHORUS_OFFLINE_REAL_STRACE:?}" "${CHORUS_OFFLINE_TRACE_DIR:?}" "${CHORUS_OFFLINE_AUDIT_CALLS:?}"

# Accept the argument forms used by the witness tests; fail on drift rather
# than forwarding options that could supersede the audit or its receipt.
if [ "$#" -ge 3 ] && [ "$1" = -f ] && [ "$2" = -qq ]; then
  shift 2
else
  echo 'offline witness strace requires -f -qq' >&2
  exit 2
fi
decode_fds=no
if [ "$1" = -y ]; then
  decode_fds=yes
  shift
fi
if [ "$#" -lt 7 ] || [ "$1" != -s ] || [ "$2" != 4096 ] || [ "$3" != -e ] || [ "$5" != -o ]; then
  echo 'unexpected offline witness strace arguments' >&2
  exit 2
fi
case "$4" in
  trace=?*) calls=${4#trace=} ;;
  *) echo 'missing offline witness syscall selection' >&2; exit 2 ;;
esac
case "$calls" in
  *[!A-Za-z0-9_,%]*) echo 'offline witness requires an additive syscall selection' >&2; exit 2 ;;
esac
output=$6
shift 6
case "$1" in
  /*) ;;
  *) echo 'offline witness executable must be an absolute path' >&2; exit 2 ;;
esac
receipt=$(mktemp "$CHORUS_OFFLINE_TRACE_DIR/witness.XXXXXX")
if [ "$decode_fds" = yes ]; then
  set -- -y -- "$@"
else
  set -- -- "$@"
fi
status=0
"$CHORUS_OFFLINE_REAL_STRACE" -f -qq -s 4096 \
  -e "trace=$calls,$CHORUS_OFFLINE_AUDIT_CALLS" -e inject=io_uring_setup:error=EPERM \
  -o "$receipt" "$@" || status=$?
test -s "$receipt"
cp -- "$receipt" "$output"
exit "$status"
