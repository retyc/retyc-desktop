#!/bin/sh
# ci-needs-macos.sh BASE: prints whether the CI needs its macOS runners, true or
# false: they are scarce and slow to come. BASE is the branch that the change
# is for. The whole change is compared, not the last push alone: a later push
# cancels the run of the one that touched macOS.
#
# master, the tags and the runs by hand do not ask: they always test macOS, for
# the common code can break it too. The Linux job checks and builds the macOS
# code in any case.
set -eu

files=$(git diff --name-only "origin/$1...HEAD")
if printf '%s\n' "$files" | grep -qE \
	-e '_(darwin|unix)(_test)?\.go$' \
	-e '^main_agent\.go$' \
	-e '^internal/vault/aesgcm' \
	-e '^internal/ui/icons/(app\.icns|tray-.*\.png)$' \
	-e '^packaging/macos/' \
	-e '^scripts/.*macos' \
	-e '^go\.(mod|sum)$' \
	-e '^Makefile$' \
	-e '^\.github/workflows/_(ci|package)\.yml$'; then
	echo true
else
	echo false
fi
