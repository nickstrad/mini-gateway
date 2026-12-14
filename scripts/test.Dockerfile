FROM golang:1.26-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends gawk jq \
    && rm -rf /var/lib/apt/lists/*

# Keep the SQL tests enabled independently of the host's DuckDB version.
RUN arch=$(dpkg --print-architecture) \
    && case "$arch" in \
        amd64) sha=c6507206baf7793c6013dbd82368469a45f20dc0e17a6f92f204602f652ed2bc ;; \
        arm64) sha=859e1875d2a9515fbb4bf8871061437a14af82320da68c753f094c4b776348fe ;; \
        *) echo "Unsupported architecture: $arch" >&2; exit 1 ;; \
    esac \
    && curl -fsSL "https://github.com/duckdb/duckdb/releases/download/v2.0.0/duckdb-cli-linux-$arch.tar.gz" -o /tmp/duckdb.tar.gz \
    && echo "$sha  /tmp/duckdb.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/duckdb.tar.gz -C /usr/local/bin \
    && rm /tmp/duckdb.tar.gz \
    && duckdb --version
ENV MG_REQUIRE_DUCKDB=1
WORKDIR /workspace
RUN git config --system --add safe.directory /workspace
CMD ["make", "test"]
