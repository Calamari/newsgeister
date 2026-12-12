#!/usr/bin/env bash
# Usage: scripts/dev-preflight.sh   (run by make dev before it starts)
#
# Stops make dev early, with the reason, when the page at APP_URL wouldn't
# be ours: a server or worker of an earlier make dev still running, another
# program on the web server's port (on 127.0.0.1, or on ::1, where browsers
# try "localhost" first while our server listens on 127.0.0.1 only). It
# also notes an APP_URL on another port than SERVER_PORT.
set -euo pipefail
cd "$(dirname "$0")/.."

value() { sed -n "s/^$1=//p" .env 2>/dev/null | tail -1 | tr -d "\"'"; }
port=$(value SERVER_PORT)
port=${port:-8000}
url=$(value APP_URL)
failed=

own=$(pgrep -f 'storage/framework/air(-queue)?/(main|worker)' || true)
left=
for pid in $own; do
	[ "$(readlink "/proc/$pid/cwd" 2>/dev/null)" = "$PWD" ] && left="$left $pid"
done
if [ -n "$left" ]; then
	echo "Still running from an earlier make dev:"
	for pid in $left; do
		ps -o pid=,etime=,args= -p "$pid" | sed 's/^/  /'
	done
	echo "End them with: kill$left"
	failed=1
fi

for host in 127.0.0.1 ::1; do
	if (exec 3<>"/dev/tcp/$host/$port") 2>/dev/null; then
		echo "Port $port on $host is taken already, so the browser wouldn't reach this app:"
		if command -v lsof >/dev/null; then
			lsof -nP -iTCP:"$port" -sTCP:LISTEN | sed 's/^/  /'
		elif command -v ss >/dev/null; then
			ss -ltnp "sport = :$port" | sed 's/^/  /'
		fi
		failed=1
	fi
done

if [ -n "$url" ]; then
	rest=${url#*://}
	authority=${rest%%/*}
	url_port=${authority##*:}
	if [ "$url_port" = "$authority" ]; then
		url_port=80
		[ "${url%%://*}" = https ] && url_port=443
	fi
	if [ "$url_port" != "$port" ]; then
		echo "Note: APP_URL ($url) is on port $url_port, but the web server listens on $port (SERVER_PORT, default 8000)."
		echo "Unless a proxy forwards APP_URL to it, set both in .env, e.g. SERVER_PORT=$url_port."
	fi
fi

[ -z "$failed" ] || exit 1
