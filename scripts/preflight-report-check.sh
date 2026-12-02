#!/bin/sh
# Check a local Markdown report before public preflight publication (PDR 008, Decision 5).
# Usage: sh scripts/preflight-report-check.sh REPORT
set -eu

# The catalog inlines this same table so the adopted script is standalone.
read_formats() {
	cat "$(dirname "$0")/preflight-credential-formats.tsv"
}
formats=$(read_formats) || { echo 'preflight-report-check: cannot read credential formats' >&2; exit 2; }
secrets=$(printf '%s\n' "$formats" | cut -f2- | paste -sd '|' -)
[ -n "$secrets" ] || { echo 'preflight-report-check: credential formats are empty' >&2; exit 2; }
private='/home/[A-Za-z0-9_]|/var/home/[A-Za-z0-9_]|/Users/[A-Za-z0-9_]|[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}'

# Publication also uses this expression to redact an individual metadata field.
if [ "$#" -eq 2 ] && [ "$1" = --pattern ] && [ "$2" = secrets ]; then
	printf '%s\n' "$secrets"
	exit 0
fi
if [ "$#" -ne 1 ]; then
	echo 'usage: sh preflight-report-check.sh REPORT' >&2
	exit 2
fi
if [ ! -f "$1" ] || [ ! -r "$1" ]; then
	echo 'preflight-report-check: expected a readable report file' >&2
	exit 2
fi

check() {
	if LC_ALL=C grep "$@" < "$report"; then
		echo 'preflight-report-check: report has a secret, a private path or an email address' >&2
		exit 1
	else
		code=$?
		if [ "$code" -ne 1 ]; then
			echo 'preflight-report-check: could not read report' >&2
			exit 2
		fi
	fi
}

report=$1
check -Eq -e "$secrets" -e "$private"
if [ -n "${HOME:-}" ]; then
	check -Fq -- "$HOME/"
fi
