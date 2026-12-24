#!/bin/bash
# Run as root, as CI does: some cases change the owner of a file.
set -euo pipefail

package_dir="$(cd "$(dirname "$0")/.." && pwd)"
files="$package_dir/rootfs/usr/share/nanokvm-go"
key="$files/tailscale-archive-keyring.gpg"
list=etc/apt/sources.list.d/tailscale.list
installed_key=usr/share/keyrings/tailscale-archive-keyring.gpg
work_dir="$(mktemp -d)"
trap 'rm -rf "$work_dir"' EXIT

mkdir "$work_dir/bin"
cat >"$work_dir/bin/dpkg-query" <<'EOF'
#!/bin/sh
[ "$*" = '-W -f ${db:Status-Status} tailscale' ] && printf %s "$TAILSCALE_STATUS"
EOF
chmod +x "$work_dir/bin/dpkg-query"

fail() { echo "FAIL: $1" >&2; exit 1; }

# Start a new root that looks like a NanoKVM.
new_root() {
	root="$work_dir/$1"
	mkdir -p "$root/usr/bin" "$root/usr/sbin" "$root/usr/share/nanokvm-go" "$root/etc/apt/sources.list.d"
	install -m 0755 /dev/null "$root/usr/bin/tailscale"
	install -m 0755 /dev/null "$root/usr/sbin/tailscaled"
	cp "$files"/* "$root/usr/share/nanokvm-go/"
}
# run_postinst [package status] [action]
run_postinst() {
	(umask 077 && DPKG_ROOT="$root" TAILSCALE_STATUS="${1-installed}" PATH="$work_dir/bin:$PATH" \
		sh "$package_dir/debian/nanokvm-go.postinst" "${2-configure}") || fail "$root: postinst failed"
}
# web_page add|remove: what the server runs.
web_page() {
	DPKG_ROOT="$root" TAILSCALE_STATUS=installed PATH="$work_dir/bin:$PATH" \
		sh "$root/usr/share/nanokvm-go/tailscale-apt-source.sh" "$1" || fail "$root: $1 failed"
}
expect_no_source() { [ ! -e "$root/$list" ] && [ ! -e "$root/$installed_key" ] || fail "$1"; }

# From https://pkgs.tailscale.com/stable/debian/trixie.noarmor.gpg
echo "3e03dacf222698c60b8e2f990b809ca1b3e104de127767864284e6c228f1fb39  $key" | sha256sum -c --quiet || fail "wrong signing key"
grep -q usr/share/nanokvm-go "$package_dir/debian/nanokvm-go.install" || fail "script and key not packaged"

new_root added
run_postinst
[ "$(cat "$root/$list")" = '# Added by nanokvm-go
deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/debian trixie main' ] || fail "source not added"
cmp -s "$key" "$root/$installed_key" || fail "key not added"
[ "$(stat -c %a "$root/$list" "$root/$installed_key" | sort -u)" = 644 ] || fail "apt cannot read the source or key"
[ "$(stat -c %a "$root/usr/share/keyrings")" = 755 ] || fail "apt cannot enter the key directory"
[ "$(ls -A "$root/etc/apt/sources.list.d")" = tailscale.list ] || fail "temporary source left behind"
[ "$(ls -A "$root/usr/share/keyrings")" = tailscale-archive-keyring.gpg ] || fail "temporary key left behind"
before="$(cd "$root" && stat -c '%i %Y' "$list" "$installed_key")"
run_postinst
[ "$(cd "$root" && stat -c '%i %Y' "$list" "$installed_key")" = "$before" ] || fail "second run changed the files"

new_root opted-out
touch "$root/$list"
run_postinst
[ ! -s "$root/$list" ] || fail "empty source file replaced"

new_root dangling
ln -s /missing "$root/$list"
run_postinst
[ -L "$root/$list" ] || fail "dangling link replaced"

deb='deb [signed-by=/my.gpg] https://pkgs.tailscale.com/stable/debian trixie main'
for other in sources.list sources.list.d/other.list sources.list.d/other.sources; do
	new_root "other-${other##*/}"
	case "$other" in
	*.sources) printf 'Types: deb\nURIs: https://PKGS.TAILSCALE.COM/stable/debian\nSuites: trixie\nComponents: main\n' ;;
	*) echo "$deb" ;;
	esac >"$root/etc/apt/$other"
	run_postinst
	expect_no_source "second source added next to $other"
done

new_root disabled
echo "# $deb" >"$root/etc/apt/sources.list.d/other.list"
run_postinst
expect_no_source "source added although the user disabled it"

new_root linked
echo "$deb" >"$root/etc/mine"
ln -s "$root/etc/mine" "$root/etc/apt/sources.list.d/mine.list"
run_postinst
expect_no_source "second source added next to a linked source"

new_root backup
echo "$deb" >"$root/etc/apt/sources.list.d/tailscale.list.save"
run_postinst
[ -s "$root/$list" ] || fail "a backup that apt ignores blocked the source"

new_root same-key
install -D -m 0644 "$key" "$root/$installed_key"
run_postinst
[ -s "$root/$list" ] || fail "source not added next to the right key"

# A key, or a key directory, that apt cannot use or that another user can change.
keys=usr/share/keyrings
while IFS='|' read -r name setup; do
	new_root "bad-key-$name"
	mkdir -p "$root/$keys"
	cp "$key" "$root/$installed_key"
	(cd "$root" && eval "$setup") || fail "$name: setup failed"
	before="$(cd "$root" && find usr/share/keyrings -printf '%p %y %m %U %l\n')"
	if DPKG_ROOT="$root" TAILSCALE_STATUS=installed PATH="$work_dir/bin:$PATH" timeout 10 \
		sh "$root/usr/share/nanokvm-go/tailscale-apt-source.sh" add 2>"$work_dir/log"; then
		fail "$name: no failure reported"
	fi
	grep -q 'tailscale source not added' "$work_dir/log" || fail "$name: no message"
	[ ! -e "$root/$list" ] || fail "$name: source added"
	[ "$(cd "$root" && find usr/share/keyrings -printf '%p %y %m %U %l\n')" = "$before" ] || fail "$name: key changed"
done <<'EOF'
other|echo own >$installed_key
unreadable|chmod 0600 $installed_key
writable|chmod 0666 $installed_key
other-owner|chown 1 $installed_key
link|ln -sf "$key" $installed_key
dangling-link|ln -sf /missing $installed_key
directory|rm $installed_key; mkdir $installed_key
pipe|rm $installed_key; mkfifo $installed_key
closed-directory|chmod 0700 $keys
writable-directory|chmod 0777 $keys
other-owner-directory|chown 1 $keys
linked-directory|mv $keys mine; ln -s ../../mine $keys
empty-closed-directory|rm $installed_key; chmod 0700 $keys
empty-writable-directory|rm $installed_key; chmod 0777 $keys
EOF

new_root unreadable-source
echo "$deb" >"$root/etc/apt/sources.list.d/other.list"
printf '#!/bin/sh\nexit 2\n' >"$work_dir/bin/grep"
chmod +x "$work_dir/bin/grep"
run_postinst 2>"$work_dir/log"
rm "$work_dir/bin/grep"
grep -q 'tailscale source not added' "$work_dir/log" || fail "no message for a source that could not be read"
expect_no_source "source added although another one could not be read"

# Reading a pipe would block the update.
new_root pipe
mkfifo "$root/etc/apt/sources.list.d/other.list"
run_postinst 2>"$work_dir/log"
[ -s "$root/$list" ] && [ ! -s "$work_dir/log" ] || fail "blocked by a pipe"

# Another program creates the source or the key while the script runs.
real_ln="$(command -v ln)"
for file in "$list" "$installed_key"; do
	new_root "collision-${file##*/}"
	printf '#!/bin/sh\necho own >"%s"\nexec %s "$@"\n' "$root/$file" "$real_ln" >"$work_dir/bin/ln"
	chmod +x "$work_dir/bin/ln"
	run_postinst 2>/dev/null
	rm "$work_dir/bin/ln"
	[ "$(cat "$root/$file")" = own ] || fail "new $file replaced"
	[ -z "$(find "$root" -name '*.dpkg-tmp')" ] || fail "temporary file left after a collision"
done
[ ! -e "$root/$list" ] || fail "source added for a key that another program created"

new_root web-page
run_postinst
web_page remove
[ ! -e "$root/$list" ] || fail "source kept after tailscale was removed"
web_page remove
web_page add
[ -s "$root/$list" ] || fail "source not added after tailscale was installed again"
web_page remove
echo "$deb" >"$root/etc/apt/sources.list.d/other.list"
web_page add
[ ! -e "$root/$list" ] || fail "second source added after tailscale was installed again"

# A removal in the web page while the script waits to add the source.
new_root removal-during-add
mkdir "$root/run"
exec 8>"$root/run/nanokvm-go-tailscale-source.lock"
flock 8
printf '#!/bin/sh\ntouch "%s"\nexec %s "$@"\n' "$work_dir/waiting" "$(command -v flock)" >"$work_dir/bin/flock"
chmod +x "$work_dir/bin/flock"
web_page add 8<&- &
for _ in {1..100}; do [ -e "$work_dir/waiting" ] && break; sleep 0.1; done
[ -e "$work_dir/waiting" ] || fail "the script did not wait for its turn"
rm "$root/usr/bin/tailscale"
flock -u 8
wait $!
expect_no_source "source added after the program was removed"

new_root web-page-own-source
run_postinst
echo "$deb" >>"$root/$list"
cp "$root/$list" "$root/mine"
web_page remove
cmp -s "$root/mine" "$root/$list" || fail "changed source removed"
rm "$root/$list"
web_page add
mv "$root/$list" "$root/mine"
ln -s "$root/mine" "$root/$list"
web_page remove
[ -L "$root/$list" ] || fail "linked source removed"

new_root no-package
run_postinst ''
expect_no_source "source added without the tailscale package"

for file in bin/tailscale sbin/tailscaled; do
	new_root "removed-in-web-page-${file##*/}"
	rm "$root/usr/$file"
	run_postinst
	expect_no_source "source added without $file"
done

new_root other-action
run_postinst installed abort-upgrade
expect_no_source "source added outside configure"

# A script that hangs is killed and does not fail the update.
new_root hanging
echo 'sleep 60' >"$root/usr/share/nanokvm-go/tailscale-apt-source.sh"
printf '#!/bin/bash\n[ "$1 $2 $3" = "-k 5 20" ] && exec %s 0.2 "${@:4}"\n' "$(command -v timeout)" >"$work_dir/bin/timeout"
chmod +x "$work_dir/bin/timeout"
run_postinst 2>"$work_dir/log"
rm "$work_dir/bin/timeout"
grep -q 'tailscale source not added' "$work_dir/log" || fail "no message for a script that hangs"

# run_postinst fails if the script does not end with status 0.
new_root blocked
rm -r "$root/etc/apt"
touch "$root/etc/apt"
run_postinst 2>/dev/null

echo "tailscale_apt_source_test: ok"
