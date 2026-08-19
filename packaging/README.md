# Packaging

Distribution-native packaging for the `gravity-operator` controller manager.
Everything here builds the same Go module (`cmd/operator`) and installs a single
binary as `/usr/bin/gravity-operator`.

The Helm chart (`charts/gravity`) and the container image
(`deploy/docker/Dockerfile.operator`, built by `scripts/build-images.sh`) are
**separate delivery channels**. Their versioning and release process are not
changed by this directory, and none of these packages installs or references
them.

AUR is intentionally not provided.

## Channels

| Channel   | Files                                        | Version   | Output package                | State |
|-----------|----------------------------------------------|-----------|-------------------------------|-------|
| Debian    | `debian/{control,rules,changelog,copyright}` | 0.1.0-1   | `gravity-operator_0.1.0-1_amd64.deb` | Built, installed in a temp root, `--version` verified |
| Fedora    | `fedora/gravity.spec`                        | 0.1.0-1   | `gravity-0.1.0-1.x86_64.rpm` (+ `.src.rpm`) | Built, `rpm -qpl` verified |
| openSUSE  | `opensuse/gravity.spec`                      | 0.1.0-0   | `gravity-0.1.0-0.x86_64.rpm` | Built, `rpm -qpl` verified |
| Gentoo    | `gentoo/gravity-0.1.0.ebuild` + `Manifest`   | 0.1.0     | ebuild                        | Module closure verified offline; `emerge` not run (host is not Gentoo) |
| Nix       | `nix/default.nix`                            | 0.1.0     | `gravity-operator` derivation | Built with nixpkgs 25.05 |
| AUR       | —                                            | —         | —                             | Not provided |

On Debian the source package is `gravity` and the binary package is
`gravity-operator`; on RPM and Gentoo the package is `gravity` and the command
is `gravity-operator`.

## Version and source

The latest upstream tag is `v0.1.0` (2025-01-06) and all channels are versioned
`0.1.0` against it. The packages resolve two different sources, which matters
for one flag:

- **Tag channels** (Fedora/openSUSE `Source0`, Gentoo `SRC_URI`, Nix `src`)
  fetch the immutable tag tarball
  `https://github.com/Sifr-Dev/Gravity/archive/refs/tags/v0.1.0.tar.gz`.
- **Debian** was built from this packaging commit, because `--version` was
  added to the manager *after* `v0.1.0`. The tag tarball predates that flag, so
  a package built strictly from `v0.1.0` cannot satisfy the required
  `gravity-operator --version` check. The binary is stamped `v0.1.0` and reports
  `v0.1.0`.

Consequence: the v0.1.0 RPM, Gentoo and Nix builds do **not** accept
`--version` (the flag exits 2 with "flag provided but not defined"). This is an
upstream tag gap, not a packaging bug. Rebuild the tag-based channels when
`v0.2.0` is tagged; see "Pending" below. Nothing here tags or publishes a
release.

The upstream tag tarball SHA-256 is
`ba43d0fba6beab72861a21520837de28ecdd604965a45892b6d581829ff69ac1`.

## Rebuilding

### Debian

`packaging/debian` is the `debian/` directory, so it must be staged at the root
of a source tree (Debian tooling always looks for `debian/` there):

```sh
work=$(mktemp -d)
tar --exclude=.git --exclude=bin -cf - . | tar -x -C "$work"
cp -a packaging/debian "$work/debian"
(cd "$work" && dpkg-buildpackage -b -uc -us -d)
```

`-d` skips the Build-Depends check for hosts without the Debian `golang-go`
package; drop it on Debian/Ubuntu. The resulting `.deb` is in the parent of
`$work`. `debian/rules` builds with the local Go toolchain, `CGO_ENABLED=0`,
and does not use debhelper.

### Fedora and openSUSE

Both specs declare `Source0` as the GitHub tag tarball. RPM resolves it by the
URL basename, so the source file in `SOURCES` is `v0.1.0.tar.gz`:

```sh
top=/tmp/rpmbuild
mkdir -p "$top"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}
curl -L -o "$top/SOURCES/v0.1.0.tar.gz" \
  https://github.com/Sifr-Dev/Gravity/archive/refs/tags/v0.1.0.tar.gz

# Fedora
rpmbuild -ba --define "_topdir $top" packaging/fedora/gravity.spec
# openSUSE
rpmbuild -ba --define "_topdir $top" packaging/opensuse/gravity.spec
```

On a non-distribution host without RPM metadata for the Go toolchain, add
`--nodeps` (as used for verification here). On Fedora/openSUSE the build
requirements are `golang >= 1.23` and `golang(API) >= 1.23` respectively. Both
specs run `go test ./...` in `%check` and install the binary with mode 0755.

### Gentoo

The ebuild is written for an overlay as `app-admin/gravity/`:

```sh
mkdir -p /var/db/repos/local/app-admin/gravity
cp packaging/gentoo/gravity-0.1.0.ebuild packaging/gentoo/Manifest \
   /var/db/repos/local/app-admin/gravity/
cd /var/db/repos/local/app-admin/gravity
pkgdev manifest          # or: repoman manifest
emerge --ask app-admin/gravity
```

The ebuild inherits `go-module.eclass` and pins every module through `EGO_SUM`,
so `src_compile` needs no network. The matching goproxy distfiles are fully
hashed in `Manifest` (203 module files plus the tag tarball). `EGO_SUM` is
deprecated by the eclass in favour of a hosted dependency tarball; it is used
here because that tarball would have to be uploaded somewhere, which is out of
scope. Migrating is mechanical once a mirror exists.

### Nix

```sh
nix-build -E 'with import <nixpkgs> {}; callPackage ./packaging/nix { }'
```

The expression is `callPackage`-shaped and does not pin nixpkgs itself.
Verification used nixpkgs `nixos-25.05` (Go 1.24). Two hashes are pinned:

- `src` — `sha256-ULQ3UPxMSG9eB8XWklfXBJsAboMQO1aIbEIiYDA7qN4=` (fetchzip/NAR
  hash of the tag tarball, not the tarball's own SHA-256)
- `vendorHash` — `sha256-PKdhiO1gqGvXOGslrJcblaQsA5qjCCFT49gyeMPt1d8=`

To move to a new tag, update `version`, refresh `src` with
`nix-prefetch-url --unpack <tag tarball>` (convert to SRI), then set
`vendorHash = lib.fakeHash;` and rebuild to read the reported hash.

## Verification performed

Commands were run on an Arch Linux x86_64 host, building amd64 artefacts.

**Debian**

- `dpkg-deb -I` reports `Package: gravity-operator`, `Version: 0.1.0-1`,
  `Architecture: amd64`, `Depends: ca-certificates`, and the MIT description.
- `dpkg-deb -c` lists exactly `./usr/bin/gravity-operator` (root:root, 0755).
- Installed into a throw-away root with
  `dpkg --root=/tmp/debroot --force-depends -i ...` (only `ca-certificates` was
  absent, which is why the dependency was overridden). `dpkg -s` reports
  `Status: install ok installed`.
- `/tmp/debroot/usr/bin/gravity-operator --version` prints `v0.1.0`.
- `file` reports a statically linked, stripped x86-64 ELF.
- Artefact SHA-256:
  `a739ea709c03b30d21878d060c1b8e8b8439d836a8df8c7c4056e9f854509e99`.

**Fedora and openSUSE**

- `rpmbuild -ba --nodeps` produced binary and source RPMs; `%check` ran
  `go test ./...` successfully.
- `rpm -qpl` on both binary RPMs lists exactly:
  `/usr/bin/gravity-operator`, `/usr/share/doc/gravity-0.1.0/README.md`,
  `/usr/share/doc/gravity-0.1.0/README.ar.md`,
  `/usr/share/licenses/gravity-0.1.0/LICENSE`.
- `rpm -qpi` reports `License: MIT`, version `0.1.0`, release `1` (Fedora) or
  `0` (openSUSE).
- SHA-256 (Fedora): `09283cbf1253625769f27652ec21a9fd9af70ca837cd5328aa127b255edb562c`
- SHA-256 (openSUSE): `2467a530bfe82173d7ecc254b4309b790e8cda94d4530560c45aecefbe97cd77`
- SHA-256 (Fedora source RPM): `d191efdd13af4cb2eee7af0f8a4206a036ad1262cd849836261c0e2232fa7f01`

**Gentoo**

`emerge` could not be run: the host is Arch Linux and has no Portage tree,
`app-portage/pkgdev` or Gentoo eclasses installed. What was verified instead:

- `bash -n` parses the ebuild.
- The tag tarball hash in `Manifest` was recomputed and matches
  `ba43d0fb...` (BLAKE2B and SHA-512 lines checked).
- The module set is complete: a local file `GOPROXY` was populated from the
  exact distfiles listed in `Manifest`, a fresh `GOMODCACHE` was used, and the
  tag source built with `GOPROXY=off` plus `go test ./... -count=1`. All four
  test packages passed. This is the same closure `go-module.eclass` provides
  from `EGO_SUM`, so an `emerge` build should only need the eclass and distfile
  fetch.

**Nix**

- `nix-build -E 'with import <nixpkgs> {}; callPackage ./packaging/nix { }'`
  with nixpkgs `nixos-25.05` completed, including `checkPhase` and install.
- The output contains `bin/gravity-operator` (stripped ELF, dynamically linked
  against nixpkgs glibc), 40.8 MB.
- `--version` is not supported by the v0.1.0 tag source (same tag gap as RPM).

## Pending and known limits

- No submission to Debian, Fedora, openSUSE, Gentoo, nixpkgs or AUR; no
  signing keys; no release tag was created or pushed.
- Debian: no `lintian`, `sbuild` or apt-based install was run. The install
  check used `dpkg --root` with `--force-depends` because the temporary root
  had no `ca-certificates`.
- Fedora/openSUSE: no `rpmlint`, `mock`, Koji or OBS build was run. Local
  builds resolve Go modules over the network; distribution build systems are
  offline, so a real submission needs vendored modules
  (`go mod vendor` in the source tarball, `obs-service-go_modules`, or an
  equivalent) — that is a packaging-policy change, not covered here.
- Gentoo: no `emerge`, `pkgcheck` or actual distfile fetch through
  `mirror://goproxy`; only the offline closure check above.
- Nix: built against nixpkgs 25.05 only, not `nixpkgs-unstable`, and not
  evaluated by `nix flake check`.
- The `--version` gap in the tag-based channels disappears once `v0.2.0` is
  tagged; the Debian version, RPM `Version`, ebuild filename, `Manifest` and
  Nix hashes must all be refreshed together at that point.
