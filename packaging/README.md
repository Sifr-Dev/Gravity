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
| Debian    | `debian/{control,rules,changelog,copyright}` | 0.2.0-1   | `gravity-operator_0.2.0-1_amd64.deb` | Built from the tag, installed in a temp root, `--version` verified |
| Fedora    | `fedora/gravity.spec`                        | 0.2.0-1   | `gravity-0.2.0-1.x86_64.rpm` (+ `.src.rpm`) | Built from the tag, installed in a temp root, `--version` verified |
| openSUSE  | `opensuse/gravity.spec`                      | 0.2.0-0   | `gravity-0.2.0-0.x86_64.rpm` | Built from the tag, `rpm -qpl` verified |
| Gentoo    | `gentoo/gravity-0.2.0.ebuild` + `Manifest`   | 0.2.0     | ebuild                        | Manifest hashes and module closure verified offline; `emerge` not run (host is not Gentoo) |
| Nix       | `nix/default.nix`                            | 0.2.0     | `gravity-operator` derivation | Built with nixpkgs 25.11, `--version` verified |
| AUR       | —                                            | —         | —                             | Not provided |

On Debian the source package is `gravity` and the binary package is
`gravity-operator`; on RPM and Gentoo the package is `gravity` and the command
is `gravity-operator`.

## Version and source

The latest upstream tag is `v0.2.0` (2025-10-18) and all channels are versioned
`0.2.0` against it. The tag includes `--version`, so every channel builds the
same source and reports `v0.2.0`:

- **Fedora/openSUSE `Source0`, Gentoo `SRC_URI`, Nix `src`** fetch the tag
  tarball
  `https://github.com/Sifr-Dev/Gravity/archive/refs/tags/v0.2.0.tar.gz`.
- **Debian** `debian/rules` also unpacks that same tag tarball and builds from
  it instead of from the tree that carries `debian/`. The upload therefore
  contains the tagged upstream source, not the packaging commit, so all
  channels ship identical source.

The GitHub Release for the tag
(`https://github.com/Sifr-Dev/Gravity/releases/tag/v0.2.0`) carries the binary
archives `gravity-operator_v0.2.0_linux_{amd64,arm64}.tar.gz` and `SHA256SUMS`.
Those are the release binaries; the source packages here use the tag archive
above.

The tag tarball is 142113 bytes. Its hashes, pinned across the recipes:

- SHA-256: `6ceed252838d098c240e23c4e5bb40c453d173f4bea0e2c1ada9b6b584757dd8`
  (`debian/rules`)
- BLAKE2B: `80e1ca6ccc47c65b280be08fe669ba70141a8d5a805fd0fb75f3ee320a82edbc8ee050a244b88b4f2f1be5bc6f731af493f30a7bd94cf444ccd16c0265cafa37`
  and SHA-512:
  `da9ca2906f536b5b508338040b24b88f7cbcf40a0ee085120fe0d6b9f4fe9a669eeeb1a5bb62657d77cde8daa6199126b6cdaa5abb99ca2618350bafbb43054f`
  (`gentoo/Manifest`)
- NAR SRI: `sha256-yPZ2+xupxtgqf6bJk44tvVZzg5WKhsO1nQ47sjdSbmw=`
  (`nix/default.nix` `src`)

## Rebuilding

### Debian

`packaging/debian` is the `debian/` directory, so it must be staged at the root
of a source tree (Debian tooling always looks for `debian/` there). The tag
tarball goes next to that tree as `gravity_0.2.0.orig.tar.gz`; `debian/rules`
verifies its pinned SHA-256 and builds from its contents:

```sh
work=$(mktemp -d)
tar --exclude=.git --exclude=bin -cf - . | tar -x -C "$work"
cp -a packaging/debian "$work/debian"
curl -L -o "$(dirname "$work")/gravity_0.2.0.orig.tar.gz" \
  https://github.com/Sifr-Dev/Gravity/archive/refs/tags/v0.2.0.tar.gz
(cd "$work" && dpkg-buildpackage -b -uc -us -d)
```

`-d` skips the Build-Depends check for hosts without the Debian `golang-go`
package; drop it on Debian/Ubuntu. The resulting `.deb` is in the parent of
`$work`. `debian/rules` builds with the local Go toolchain, `CGO_ENABLED=0`,
and does not use debhelper. Because the build source is the tag tarball,
changes to the packaging commit do not leak into the binary.

### Fedora and openSUSE

Both specs declare `Source0` as the GitHub tag tarball. RPM resolves it by the
URL basename, so the source file in `SOURCES` is `v0.2.0.tar.gz`:

```sh
top=/tmp/rpmbuild
mkdir -p "$top"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}
curl -L -o "$top/SOURCES/v0.2.0.tar.gz" \
  https://github.com/Sifr-Dev/Gravity/archive/refs/tags/v0.2.0.tar.gz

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
cp packaging/gentoo/gravity-0.2.0.ebuild packaging/gentoo/Manifest \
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
Verification used nixpkgs `nixos-25.11`. Two hashes are pinned:

- `src` — `sha256-yPZ2+xupxtgqf6bJk44tvVZzg5WKhsO1nQ47sjdSbmw=` (fetchzip/NAR
  hash of the tag tarball, not the tarball's own SHA-256)
- `vendorHash` — `sha256-PKdhiO1gqGvXOGslrJcblaQsA5qjCCFT49gyeMPt1d8=`
  (unchanged: `go.mod` and `go.sum` did not change between v0.1.0 and v0.2.0)

To move to a new tag, update `version`, refresh `src` with
`nix-prefetch-url --unpack <tag tarball>` (convert to SRI), then set
`vendorHash = lib.fakeHash;` and rebuild to read the reported hash.

## Verification performed

Commands were run on an Arch Linux x86_64 host, building amd64 artefacts from
the `v0.2.0` tag tarball.

**Debian**

- `dpkg-deb -I` reports `Package: gravity-operator`, `Version: 0.2.0-1`,
  `Architecture: amd64`, `Depends: ca-certificates`, and the MIT description.
- `dpkg-deb -c` lists exactly `./usr/bin/gravity-operator` (root:root, 0755).
- Installed into a throw-away root with
  `dpkg --root=/tmp/debroot --force-depends -i ...` (only `ca-certificates` was
  absent, which is why the dependency was overridden; `dpkg --root` needs
  root). `dpkg -s` reports `Status: install ok installed`.
- `/tmp/debroot/usr/bin/gravity-operator --version` prints `v0.2.0`.
- `file` reports a statically linked, stripped x86-64 ELF.
- Artefact SHA-256:
  `8248c9a75197bc7d4d0763a8efe81526bdb14685281a10fd0caa0f5b6ac74b77`.

**Fedora and openSUSE**

- `rpmbuild -ba --nodeps` produced binary and source RPMs; `%check` ran
  `go test ./...` successfully.
- `rpm -qpl` on the binary RPMs lists exactly:
  `/usr/bin/gravity-operator`, `/usr/share/doc/gravity-0.2.0/README.md`,
  `/usr/share/doc/gravity-0.2.0/README.ar.md`,
  `/usr/share/licenses/gravity-0.2.0/LICENSE`.
- `rpm -qpi` reports `License: MIT`, version `0.2.0`, release `1` (Fedora) or
  `0` (openSUSE).
- The Fedora binary RPM was installed into a throw-away root with
  `rpm --root=... --nodeps -i`; the installed
  `/usr/bin/gravity-operator --version` prints `v0.2.0`.
- SHA-256 (Fedora): `df1dd70fe4a457957928c4a19101443ee3d69a461acee9d0e3ef3ff4fcd600f5`
- SHA-256 (openSUSE): `5b7ed39ad88ed91d3bb1b62e3a204b63090eb51e99d09675a23cc8a04d859d09`
- SHA-256 (Fedora source RPM): `75161768a485502eb6197419f05a219fae37747c65a155fe89982d349d76ffcc`
- SHA-256 (openSUSE source RPM): `ea53da706660399d53e4498b6199f1ebd2bb543c6ec5e633d6556e8d6e4d0c2b`

**Gentoo**

`emerge` could not be run: the host is Arch Linux and has no Portage tree,
`app-portage/pkgdev` or Gentoo eclasses installed. What was verified instead:

- `bash -n` parses `gravity-0.2.0.ebuild`.
- The tag tarball hashes in `Manifest` were recomputed from the downloaded
  archive: size 142113, BLAKE2B and SHA-512 both match.
- `SRC_URI` resolves the tag archive to `${P}.tar.gz`, i.e.
  `gravity-0.2.0.tar.gz`, which is the file named in `Manifest`.
- The module set is unchanged from v0.1.0 (`go.mod`/`go.sum` are identical),
  so the previously verified offline `EGO_SUM` closure still applies: with a
  fresh `GOMODCACHE`, the tag source builds and `go test ./... -count=1` passes
  with `GOPROXY=off`. All four test packages passed. This is the same closure
  `go-module.eclass` provides, so an `emerge` build should only need the eclass
  and distfile fetch.

**Nix**

- `nix build --impure -E 'with import <nixpkgs> {}; callPackage ./packaging/nix { }'`
  with nixpkgs `nixos-25.11` completed, including `checkPhase` and install.
- The output contains `bin/gravity-operator` (stripped ELF, dynamically linked
  against nixpkgs glibc), 40.9 MB.
- The built `bin/gravity-operator --version` prints `v0.2.0`.

## Pending and known limits

- No submission to Debian, Fedora, openSUSE, Gentoo, nixpkgs or AUR; no
  signing keys.
- Debian: no `lintian`, `sbuild` or apt-based install was run. The install
  check used `dpkg --root` with `--force-depends` because the temporary root
  had no `ca-certificates`. The build accepts only the pinned tag tarball, so a
  future packaging-only change still needs a new upstream tag (or a
  `-revision` bump with an updated pin) to enter the binary.
- Fedora/openSUSE: no `rpmlint`, `mock`, Koji or OBS build was run. Local
  builds resolve Go modules over the network; distribution build systems are
  offline, so a real submission needs vendored modules
  (`go mod vendor` in the source tarball, `obs-service-go_modules`, or an
  equivalent) — that is a packaging-policy change, not covered here.
- Gentoo: no `emerge`, `pkgcheck` or actual distfile fetch through
  `mirror://goproxy`; only the hash and offline closure checks above.
- Nix: built against nixpkgs 25.11 only, not `nixpkgs-unstable`, and not
  evaluated by `nix flake check`.
