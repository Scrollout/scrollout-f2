# Debian testing: smtpd_reject_filter_maps needs Postfix 3.11, and Debian stable has 3.10.
FROM debian:testing-20261218-slim@sha256:c6d4cef12c1a0f453bf3ef1c52ec1f04011339e201b839d8d81cb9ad400c10e0
# The snapshot gives each build the same packages. The upgrade also takes its fixes for the packages of the base image.
# "set -e" ends the step at the first command that fails.
RUN set -e; \
    rm /etc/apt/sources.list.d/*; \
    echo "deb [check-valid-until=no] http://snapshot.debian.org/archive/debian/20261229T000000Z testing main" >/etc/apt/sources.list; \
    apt-get -o Acquire::Retries=5 update; \
    echo "postfix postfix/main_mailer_type select No configuration" >/tmp/answers; debconf-set-selections /tmp/answers; rm /tmp/answers; \
    DEBIAN_FRONTEND=noninteractive apt-get upgrade -y; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends postfix=3.11.8-2; \
    rm -rf /var/lib/apt/lists/* /var/log/*
COPY main.cf master.cf reply-codes commands delivery-status /etc/postfix/
RUN chmod 644 /etc/postfix/main.cf /etc/postfix/master.cf /etc/postfix/reply-codes /etc/postfix/commands /etc/postfix/delivery-status \
    && postfix check \
    && mv /etc/postfix /usr/share/f2-postfix && mkdir /etc/postfix
COPY --chmod=755 start.sh /usr/local/bin/start-mta-in
ENTRYPOINT ["/usr/local/bin/start-mta-in"]
