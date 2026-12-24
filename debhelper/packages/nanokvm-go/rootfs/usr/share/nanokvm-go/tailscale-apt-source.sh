#!/bin/sh
# Usage: tailscale-apt-source.sh add|remove
#
# The image has the tailscale package but not its apt source, and "tailscale
# update" needs that source. nanokvm-go.postinst adds it. The server adds it when
# Tailscale is installed in the web page and removes it when Tailscale is removed.

root="${DPKG_ROOT:-}"
source_file="$root/etc/apt/sources.list.d/tailscale.list"
key_file="$root/usr/share/keyrings/tailscale-archive-keyring.gpg"
our_key="$root/usr/share/nanokvm-go/tailscale-archive-keyring.gpg"
lock_file="$root/run/nanokvm-go-tailscale-source.lock"

print_source() {
	printf '%s\n' '# Added by nanokvm-go' \
		'deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/debian trixie main'
}

# apt reads as another user, and only root may be able to change what it reads.
is_safe() { # <path> <find type> <permission that others need>
	[ -n "$(find "$1" -maxdepth 0 -type "$2" -uid "$(id -u)" -perm "-o=$3" ! -perm /022)" ]
}

# publish_file <path>: write standard input to a new file that apt can read. Fail
# if the path exists.
publish_file() (
	umask 022
	mkdir -p "${1%/*}" || return 1
	if ! is_safe "${1%/*}" d x; then
		echo "nanokvm-go: ${1%/*} has the wrong owner or permissions, tailscale source not added" >&2
		return 1
	fi
	temporary_file="$(mktemp "$1.XXXXXX.dpkg-tmp")" || return 1
	cat >"$temporary_file" && chmod 0644 "$temporary_file" && sync "$temporary_file" &&
		ln -T "$temporary_file" "$1"
	result=$?
	rm -f "$temporary_file"
	return "$result"
)

# Write the same two files as Tailscale's own setup instructions, and leave any
# Tailscale source or key that is already there alone.
add_source() {
	if [ -e "$source_file" ] || [ -L "$source_file" ]; then
		return 0
	fi
	# The web page removes the program but not the package.
	if [ ! -x "$root/usr/bin/tailscale" ] || [ ! -x "$root/usr/sbin/tailscaled" ] ||
		[ "$(dpkg-query -W -f '${db:Status-Status}' tailscale 2>/dev/null)" != "installed" ]; then
		return 0
	fi
	# apt stops working if two sources name different keys for the same repository.
	# A disabled source counts too: the user chose to have it that way.
	for file in "$root/etc/apt/sources.list" \
		"$root/etc/apt/sources.list.d"/*.list "$root/etc/apt/sources.list.d"/*.sources; do
		[ -f "$file" ] || continue
		LC_ALL=C grep -qiF pkgs.tailscale.com "$file"
		case $? in
		0) return 0 ;;
		1) ;;
		*) return 1 ;; # grep printed why it cannot read the file
		esac
	done

	if [ ! -e "$key_file" ] && [ ! -L "$key_file" ]; then
		publish_file "$key_file" <"$our_key" || return 1
	fi
	if ! is_safe "${key_file%/*}" d x || ! is_safe "$key_file" f r || ! cmp -s "$our_key" "$key_file"; then
		echo "nanokvm-go: apt cannot use $key_file, tailscale source not added" >&2
		return 1
	fi
	print_source | publish_file "$source_file"
}

# The package stays registered when the web page removes Tailscale. With the
# source, "apt upgrade" would bring back a program that cannot start. A source
# that the user added or changed is left alone.
remove_source() {
	if [ -f "$source_file" ] && [ ! -L "$source_file" ] && print_source | cmp -s - "$source_file"; then
		rm -f "$source_file"
	fi
}

case "$1" in
add | remove) ;;
*)
	echo "usage: $0 add|remove" >&2
	exit 2
	;;
esac

# An add that runs during a removal must not put the source back: it checks for the
# program only while it has this lock. Only root can open the file and hold it.
umask 077
mkdir -p "$root/run" && exec 9>"$lock_file" && flock -w 10 9 || exit 1
"$1_source"
