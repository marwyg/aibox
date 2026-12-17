# COPR, Fedora's service for personal package repositories, runs `make srpm` from
# this file to get the source package of aibox. It then builds the RPM from that,
# as aibox.spec says, on a computer without access to the internet. So everything
# the build needs, including the Go libraries, has to be in the source package.
#
# COPR runs this as root in a new container with access to the internet, and gives
# outdir, the folder for the source package. To try it on Fedora, as your normal
# user and with git, golang and rpm-build installed:
#
#     make -f .copr/Makefile source-package outdir=/tmp/aibox-copr
#     rpmbuild --rebuild /tmp/aibox-copr/*.src.rpm

# The last version tag, for example 0.1.0. Between two releases, the number of
# commits since then and the commit are added, such as 0.1.0^12.g79cfd13; RPM
# counts that as newer than 0.1.0 and older than 0.1.1.
version = $(shell git describe --tags --match 'v*' | sed 's/^v//; s/-/^/; s/-/./')
name = aibox-$(version)

.PHONY: srpm
srpm:
	dnf install --assumeyes git golang rpm-build
	# The source code belongs to another user than root, which git refuses otherwise.
	git config --global --add safe.directory "$(CURDIR)"
	$(MAKE) -f .copr/Makefile source-package outdir="$(outdir)"

# The part that needs no root.
.PHONY: source-package
source-package:
	test -n "$(version)" || { echo "No version tag found in the git history."; exit 1; }
	rm -rf copr-build
	mkdir -p copr-build
	git archive --prefix="$(name)/" HEAD | tar --extract --directory copr-build
	cd "copr-build/$(name)" && go mod vendor
	tar --create --gzip --file "copr-build/$(name).tar.gz" --directory copr-build "$(name)"
	{ echo "%global aibox_version $(version)"; cat .copr/aibox.spec; } > copr-build/aibox.spec
	rpmbuild -bs copr-build/aibox.spec \
		--define "_sourcedir $(CURDIR)/copr-build" \
		--define "_srcrpmdir $(outdir)"
	rm -rf copr-build
