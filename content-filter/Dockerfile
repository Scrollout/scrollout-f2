# The lists of the release. The Rspamd project publishes them under the licence Apache-2.0, without version numbers.
# So the version is a commit. Before each release, take the newest one: git ls-remote https://github.com/rspamd/maps.git master
FROM debian:testing-20261218-slim@sha256:c6d4cef12c1a0f453bf3ef1c52ec1f04011339e201b839d8d81cb9ad400c10e0 AS lists
ADD https://github.com/rspamd/maps.git#7c6db9593bf79be6f31a7c818d87fc0828efa3eb /maps
RUN rm /etc/apt/sources.list.d/* \
    && echo "deb [check-valid-until=no] http://snapshot.debian.org/archive/debian/20261220T000000Z testing main" >/etc/apt/sources.list \
    && apt-get -o Acquire::Retries=5 update && apt-get install -y --no-install-recommends zstd=1.6.0+dfsg-0.4
# Rspamd asks for these names. The time stamps are fixed, so the same lists give the same image.
RUN mkdir -p /lists/freemail /lists/rspamd && cp /maps/LICENSE /lists/ \
    && for file in /maps/freemail/*.txt /maps/rspamd/*.inc; do zstd -q -19 "$file" -o "/lists/${file#/maps/}.zst"; done \
    && find /lists -exec touch --date=@0 {} +

FROM rspamd/rspamd:4.3.4@sha256:c153d32e63c872db3541c666edc5768b95c3b9a0585264126fd45e9bf8915cf8
COPY --from=lists /lists /usr/share/f2-lists
COPY local.d /etc/rspamd/local.d
COPY override.d /etc/rspamd/override.d
COPY --chmod=755 start.sh /usr/local/bin/start-content-filter
# A folder instead of a web address: Rspamd downloads nothing.
ENV RSPAMD_MAPS_MIRROR=/usr/share/f2-lists
CMD ["/usr/local/bin/start-content-filter"]
