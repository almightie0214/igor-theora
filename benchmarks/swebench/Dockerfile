ARG BASE_IMAGE
FROM ${BASE_IMAGE} AS git-builder
USER root
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
       build-essential ca-certificates curl xz-utils zlib1g-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /tmp/theora-git
# Source checksum: https://www.kernel.org/pub/software/scm/git/sha256sums.asc
# Only local Git operations are needed after solver remotes are removed.
RUN curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
      --output git.tar.xz https://www.kernel.org/pub/software/scm/git/git-2.56.0.tar.xz \
    && echo '26c56c296b38c0695b26fa95f475f1d01704d2d38e73465ca30b0b2f5dc789d3  git.tar.xz' | sha256sum -c - \
    && tar -xf git.tar.xz --strip-components=1 \
    && make -j2 prefix=/opt/theora-tools NO_CURL=YesPlease NO_OPENSSL=YesPlease \
       NO_EXPAT=YesPlease NO_GETTEXT=YesPlease NO_TCLTK=YesPlease \
       NO_PERL=YesPlease NO_PYTHON=YesPlease NO_RUST=YesPlease all \
    && make prefix=/opt/theora-tools NO_CURL=YesPlease NO_OPENSSL=YesPlease \
       NO_EXPAT=YesPlease NO_GETTEXT=YesPlease NO_TCLTK=YesPlease \
       NO_PERL=YesPlease NO_PYTHON=YesPlease NO_RUST=YesPlease install \
    && test "$(/opt/theora-tools/bin/git --version)" = 'git version 2.56.0'

FROM ${BASE_IMAGE}
USER root
COPY --from=git-builder /opt/theora-tools /opt/theora-tools
ENV PATH="/opt/theora-tools/bin:${PATH}"
