FROM quay.io/keycloak/keycloak:26.8.4@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165 AS build
ENV KC_DB=postgres KC_HEALTH_ENABLED=true
COPY themes/f2 /opt/keycloak/themes/f2
RUN /opt/keycloak/bin/kc.sh build

FROM quay.io/keycloak/keycloak:26.8.4@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165
COPY --from=build /opt/keycloak/ /opt/keycloak/
COPY f2-realm.json /opt/keycloak/data/import/f2-realm.json
# The 100,000 most used passwords of known data breaches, from the NCSC. The policy of the realm refuses them.
# SecLists publishes the list under the MIT License.
ADD --chmod=u=rwX,go=rX --checksum=sha256:c2e5696882c603b76bb67a47ee970897e5a76fc4c3f5547abe3d0ca340c576e0 https://raw.githubusercontent.com/danielmiessler/SecLists/f66131307c02c616e16aac8178c7b4f6ebcbe9c0/Passwords/Common-Credentials/100k-most-used-passwords-NCSC.txt /opt/keycloak/data/password-blacklists/common-passwords.txt
ADD --chmod=u=rwX,go=rX --checksum=sha256:3dbdc93d5f8829de0941744841730a09c106d0732e5ae0e98ca1d77be7ded66c https://raw.githubusercontent.com/danielmiessler/SecLists/f66131307c02c616e16aac8178c7b4f6ebcbe9c0/LICENSE /opt/keycloak/data/password-blacklists/LICENSE
USER 1000
ENTRYPOINT ["/opt/keycloak/bin/kc.sh"]
CMD ["start", "--optimized", "--import-realm"]
