#!/bin/sh
# Install gone-desktop into a staging root (DESTDIR) or directly onto a
# system. Both DESTDIR and PREFIX honour the usual semantics:
#
#   DESTDIR=/tmp/stage PREFIX=/usr ./install.sh ./gone-desktop
#   PREFIX=/usr/local ./install.sh
#
# The absolute binary directory is substituted into the .desktop, systemd
# and sparkd templates through the @@BINDIR@@ placeholder.

set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
PREFIX=${PREFIX:-/usr/local}
DESTDIR=${DESTDIR:-}
BINDIR=
SRC=

usage() {
	cat <<EOF
usage: $0 [options] [binary]

Options:
  --prefix=DIR     installation prefix (default: $PREFIX)
  --destdir=DIR    staging root prefixed to every path (default: none)
  --bindir=DIR     binary directory (default: PREFIX/bin)
  -h, --help       show this help

binary defaults to ./gone-desktop in the current directory.
EOF
}

while [ "$#" -gt 0 ]; do
	case "$1" in
	--prefix=*)
		PREFIX=${1#--prefix=}
		shift
		;;
	--destdir=*)
		DESTDIR=${1#--destdir=}
		shift
		;;
	--bindir=*)
		BINDIR=${1#--bindir=}
		shift
		;;
	-h|--help)
		usage
		exit 0
		;;
	-*)
		echo "install.sh: unknown option $1" >&2
		exit 2
		;;
	*)
		if [ -n "$SRC" ]; then
			echo "install.sh: too many arguments" >&2
			exit 2
		fi
		SRC=$1
		shift
		;;
	esac
done

[ -n "$BINDIR" ] || BINDIR="$PREFIX/bin"
[ -n "$SRC" ] || SRC="./gone-desktop"
if [ ! -f "$SRC" ]; then
	echo "install.sh: binary not found: $SRC (run make build first)" >&2
	exit 1
fi

# root joins DESTDIR with an absolute in-system path.
root() { printf '%s%s' "$DESTDIR" "$1"; }
subst() { sed "s|@@BINDIR@@|$BINDIR|g" "$1"; }

install -d "$(root "$BINDIR")"
install -m 0755 "$SRC" "$(root "$BINDIR")/gone-desktop"

install -d "$(root "$PREFIX/share/xsessions")"
subst "$SCRIPT_DIR/gone-desktop.desktop" > "$(root "$PREFIX/share/xsessions")/gone-desktop.desktop"
chmod 0644 "$(root "$PREFIX/share/xsessions")/gone-desktop.desktop"

install -d "$(root "$PREFIX/lib/systemd/user")"
subst "$SCRIPT_DIR/gone-desktop.service" > "$(root "$PREFIX/lib/systemd/user")/gone-desktop.service"
chmod 0644 "$(root "$PREFIX/lib/systemd/user")/gone-desktop.service"

install -d "$(root /etc/udev/rules.d)"
install -m 0644 "$SCRIPT_DIR/99-gone-desktop.rules" "$(root /etc/udev/rules.d)/99-gone-desktop.rules"

install -d "$(root /etc/sparkd)"
subst "$SCRIPT_DIR/gone-desktop-sparkd.unit" > "$(root /etc/sparkd)/gone-desktop.service"
chmod 0644 "$(root /etc/sparkd)/gone-desktop.service"

# Configuration directories. Users get a writable XDG config directory; the
# prefix directory holds shipped defaults and documentation.
install -d "$(root /etc/xdg/gone-desktop)"
install -d "$(root "$PREFIX/share/gone-desktop")"
install -m 0644 "$SCRIPT_DIR/apps.json" "$(root "$PREFIX/share/gone-desktop")/apps.json"

echo "installed gone-desktop to $(root "$BINDIR")"
