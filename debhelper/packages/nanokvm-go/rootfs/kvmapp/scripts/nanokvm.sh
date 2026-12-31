#!/usr/bin/env bash
set -euo pipefail
IFS=$'\n\t'

readonly APP_ROOT="/var/lib/nanokvm-runtime/kvmapp"
readonly SCRIPTS_ROOT="/kvmapp/scripts"
readonly LOG_DIR="/var/log/nanokvm-go"
readonly LOG_FILE="${LOG_DIR}/nanokvm-go.log"
readonly TARGETS=(
    "${APP_ROOT}/server/NanoKVM-Server"
)

declare -A CHILD_PIDS=()
declare -A FAIL_COUNTS=()
declare -A WAS_RESTARTED=()

MAX_FAILS=3
LOG_MAX_SIZE=$((10 * 1024 * 1024))

check_log_size() {
    if [ -f "$LOG_FILE" ]; then
        local log_size
        log_size=$(stat -c%s "$LOG_FILE")
        if [ "$log_size" -gt "$LOG_MAX_SIZE" ]; then
            echo "$(date) - Log file exceeded 10MB, rotating..." >>"$LOG_FILE"
            mv -f "$LOG_FILE" "${LOG_FILE}.1" 2>/dev/null || true
            : >"$LOG_FILE"
            echo "$(date) - Log file cleared" >>"$LOG_FILE"
        fi
    fi
}

graceful_stop() {
    echo "$(date) - Received stop signal, terminating child processes..." >>"$LOG_FILE"
    for pid in "${CHILD_PIDS[@]}"; do
        kill -SIGTERM -- "$pid" 2>/dev/null || true
        wait "$pid" 2>/dev/null || true
    done
    echo "$(date) - NanoKVM Go service has stopped" >>"$LOG_FILE"
    exit 0
}

#==================== main ====================#
mkdir -p "$LOG_DIR"
echo "$(date) - Starting nanokvm-go service" >>"$LOG_FILE"

trap graceful_stop SIGTERM SIGINT

while true; do
    check_log_size
    for target in "${TARGETS[@]}"; do
        exe_name="$(basename -- "$target")"
        pid="${CHILD_PIDS[$exe_name]:-}"

        if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
            FAIL_COUNTS["$exe_name"]=0
            WAS_RESTARTED["$exe_name"]="no"
            continue
        fi

        if ! pgrep -f "^${target}$" >/dev/null; then
            echo "$(date) - Restart: $target" >>"$LOG_FILE"
            "$target" >>"$LOG_DIR/${exe_name}.log" 2>&1 &
            pid=$!
            CHILD_PIDS["$exe_name"]=$pid
            echo "$(date) - Started $exe_name (PID:$pid)" >>"$LOG_FILE"

            if [ "${WAS_RESTARTED[$exe_name]:-no}" = "yes" ]; then
                ((FAIL_COUNTS["$exe_name"]++)) || true
            else
                FAIL_COUNTS["$exe_name"]=1
            fi
            WAS_RESTARTED["$exe_name"]="yes"

            if [ ${FAIL_COUNTS["$exe_name"]} -ge ${MAX_FAILS} ]; then
                echo "$(date) - $exe_name restarted ${FAIL_COUNTS["$exe_name"]} times, exiting" >>"$LOG_FILE"
                exit 1
            fi
        else
            FAIL_COUNTS["$exe_name"]=0
            WAS_RESTARTED["$exe_name"]="no"
        fi
    done
    sleep 2
done
