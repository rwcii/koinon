#!/bin/sh
# Refuses a decision board verdict ID in text. A verdict ID exists only in one machine's
# store, so a commit, a pull request or a document cites the repository record that holds the
# decision (#536, #589, #723).
usage() {
  echo "usage: git diff BASE | sh scripts/decision-citations.sh --stdin" >&2
  exit 2
}

if [ "$#" -ne 1 ] || [ "$1" != "--stdin" ] || [ -t 0 ]; then
  usage
fi

awk '
  tolower($0) ~ /verdicts?( id)? #?[0-9]+/ {
    print NR ":" $0
    found = 1
  }
  END {
    if (NR == 0) exit 2
    exit found
  }
' >&2
case $? in
  0) exit 0 ;;
  1)
    echo "Cite the repository record that holds the decision, not its verdict ID (#536, #723)." >&2
    exit 1
    ;;
  *) usage ;;
esac
