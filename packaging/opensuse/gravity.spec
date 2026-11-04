%global debug_package %{nil}

Name:           gravity
Version:        0.2.0
Release:        0
Summary:        SLO-gated progressive delivery operator for Kubernetes
License:        MIT
Group:          System/Management
URL:            https://github.com/Sifr-Dev/Gravity
Source0:        %{url}/archive/refs/tags/v%{version}.tar.gz

BuildRequires:  golang(API) >= 1.23

%description
Gravity is a Kubernetes operator that rolls a workload out through canary or
blue/green steps and rolls it back automatically when the error-rate or
p99-latency SLOs measured by Prometheus are breached.

The package installs the gravity-operator controller manager in /usr/bin.

%prep
%autosetup -n Gravity-%{version}

%build
export CGO_ENABLED=0
export GOFLAGS=-mod=mod
go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X github.com/Sifr-Dev/Gravity/internal/operator.Version=v%{version}" \
    -o bin/gravity-operator ./cmd/operator

%check
go test ./... -count=1

%install
install -Dpm 0755 bin/gravity-operator %{buildroot}%{_bindir}/gravity-operator

%files
%license LICENSE
%doc README.md README.ar.md
%{_bindir}/gravity-operator

%changelog
* Thu Dec 03 2026 Mohamed Salahy <264395179+mohamedsalahi@users.noreply.github.com> - 0.2.0-0
- Update to v0.2.0: --version, root command and release assets.
- Build from the published v0.2.0 tag tarball.

* Thu Dec 03 2026 Mohamed Salahy <264395179+mohamedsalahi@users.noreply.github.com> - 0.1.0-0
- Initial RPM packaging for openSUSE.
