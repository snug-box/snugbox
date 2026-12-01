#!/bin/sh
# Run the named step inside a disposable KVM guest with a locally supplied
# native package. No source checkout or development tools are used.
set -eu
phase=${1:?install|seed|replace|remove}
pkg=${2:-}
case "$(systemd-detect-virt --vm)" in kvm|qemu) ;; *) echo "requires a disposable VM" >&2; exit 2 ;; esac
work=/var/tmp/snugbox-package-rehearsal
install -d -m 0755 "$work"
settings=/etc/snugbox/snugboxd.env
install_package() {
	case "$pkg" in
	*.deb) dpkg -i "$pkg" ;;
	*.rpm)
		# Snapshot version strings contain Git hashes. Their RPM ordering can
		# differ from the chronological order of two local builds.
		if [ "$phase" = replace ]; then rpm -Uvh --replacepkgs --oldpackage "$pkg"; else rpm -Uvh "$pkg"; fi
		;;
	*) echo "name the local native package" >&2; exit 2 ;;
	esac
}
wait_for_analysis() {
	for _ in $(seq 1 90); do
		if snugbox fit --list >"$work/findings.txt" 2>/dev/null; then return; fi
		sleep 2
	done
	echo "no watcher analysis was available" >&2
	exit 1
}
records() {
	python3 - "$work" "$1" <<'PY'
import hashlib, json, pathlib, sqlite3, sys
base=pathlib.Path(sys.argv[1])
manifest=base/"records.json"
helper=pathlib.Path("/var/lib/snugbox-helper")
db=next(pathlib.Path("/var/lib/snugbox").glob("*.db"))
def digest(data): return hashlib.sha256(data).hexdigest()
settings=pathlib.Path("/etc/snugbox/snugboxd.env")
if not settings.exists(): settings=settings.with_suffix(".env.rpmsave")
with sqlite3.connect(db.as_uri()+"?mode=ro",uri=True) as con:
    if sys.argv[2]=="save":
        point=con.execute("SELECT t,hard,total FROM box_10s ORDER BY t LIMIT 1").fetchone()
        assert point
        journal=(helper/"journal").read_bytes()
        files={str(p.relative_to(helper)):digest(p.read_bytes()) for p in (helper/"undo").rglob("*") if p.is_file()}
        assert journal and files
        manifest.write_text(json.dumps(dict(settings=digest(settings.read_bytes()),point=point,
                                      length=len(journal),journal=digest(journal),files=files)))
    else:
        saved=json.loads(manifest.read_text())
        assert digest(settings.read_bytes())==saved["settings"],"settings differ"
        assert list(con.execute("SELECT t,hard,total FROM box_10s WHERE t=?",(saved["point"][0],)).fetchone())==saved["point"],"historical observation differs"
        assert digest((helper/"journal").read_bytes()[:saved["length"]])==saved["journal"],"journal prefix differs"
        assert all(digest((helper/n).read_bytes())==h for n,h in saved["files"].items()),"rollback snapshot differs"
        print("PASS settings, original observation, journal prefix and",len(saved["files"]),"rollback files")
PY
}
enable_after_audit() {
	python3 - "$work/offline.json" <<'PY'
import json,sys
a=json.load(open(sys.argv[1]))
print("Offline audit",a["started"],a["ended"],a["estimate"]["snug_bytes"],"bytes",a["estimate"]["confidence"],"confidence")
PY
	printf '\n# Local rehearsal configuration\nSNUGBOX_OFFLINE=true\n' >>"$settings"
	snugbox watch install
	wait_for_analysis
	snugbox watch status
	echo "PASS clean local package and one-minute audit"
}
case "$phase" in
install)
	[ ! -e /usr/bin/snugbox ]
	[ ! -e /var/lib/snugbox ]
	sed -n 's/^PRETTY_NAME=//p' /etc/os-release
	uname -rm
	systemctl --version | head -1
	echo "Installing $(basename "$pkg")"
	case "$pkg" in
	*.deb) dpkg-deb -f "$pkg" Package Architecture Depends; dpkg-deb --contents "$pkg" >"$work/contents" ;;
	*.rpm) rpm -qp --queryformat '%{NAME} %{ARCH}\n' "$pkg"; rpm -qpl "$pkg" >"$work/contents" ;;
	esac
	install_package
	for name in snugbox snugboxd snugbox-helper; do test -x "/usr/libexec/snugbox/$name"; done
	test "$(readlink -f /usr/bin/snugbox)" = /usr/libexec/snugbox/snugbox
	systemd-analyze verify /usr/lib/systemd/system/snugboxd.service /usr/lib/systemd/system/snugbox-helper.socket /usr/lib/systemd/system/snugbox-helper.service
	for unit in snugboxd.service snugbox-helper.socket; do
		if systemctl is-enabled --quiet "$unit" || systemctl is-active --quiet "$unit"; then exit 1; fi
	done
	snugbox version
	snugbox doctor
	rc=0
	snugbox audit --offline --for 1m --json >"$work/offline.json" || rc=$?
	case "$rc" in 0|3) ;; *) exit "$rc" ;; esac
	echo "Offline audit exit $rc (3 indicates a completed report with findings)"
	enable_after_audit
	;;
resume-after-audit)
	enable_after_audit
	;;
seed)
	wait_for_analysis
	snugbox fit --dry-run swap >"$work/preview.txt"
	snugbox fit swap --yes >"$work/applied.txt"
	snugbox undo --last >"$work/undone.txt"
	snugbox fit --status
	records save
	records check
	;;
replace)
	[ -s "$work/records.json" ]
	before=$(systemctl show -p MainPID --value snugboxd.service)
	echo "Replacing installed package with $(basename "$pkg")"
	install_package
	after=$(systemctl show -p MainPID --value snugboxd.service)
	[ "$before" != "$after" ] && [ "$after" != 0 ]
	systemctl is-enabled --quiet snugboxd.service
	wait_for_analysis
	records check
	snugbox version
	;;
remove)
	[ -s "$work/records.json" ]
	if command -v dpkg >/dev/null; then dpkg -r snugbox; else rpm -e snugbox; fi
	test ! -e /usr/bin/snugbox
	if systemctl is-active --quiet snugboxd.service; then exit 1; fi
	records check
	echo "PASS removal retained recovery records"
	;;
*) exit 2 ;;
esac
