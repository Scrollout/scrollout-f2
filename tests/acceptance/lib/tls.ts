import type { X509Certificate } from "node:crypto";
import { connect, type ConnectionOptions } from "node:tls";
import { expect } from "@playwright/test";

interface Handshake {
  readonly protocol: string | null;
  readonly keyExchange: string;
  readonly certificateKey: string;
}

/** Type and size of the key in a certificate, e.g. `ec secp384r1` or `rsa 2048`. */
export function keyOf(certificate: X509Certificate | undefined): string {
  if (certificate === undefined) {
    throw new Error("no certificate");
  }
  const { asymmetricKeyType, asymmetricKeyDetails } = certificate.publicKey;
  return `${asymmetricKeyType} ${asymmetricKeyDetails?.namedCurve ?? asymmetricKeyDetails?.modulusLength}`;
}

/** Opens a TLS connection from the admin network, with a check of the certificate. */
export async function handshake(host: string, options: ConnectionOptions = {}): Promise<Handshake> {
  const { promise, resolve, reject } = Promise.withResolvers<Handshake>();
  const socket = connect({ host, port: 443, servername: host, ...options }, () => {
    const info = socket.getEphemeralKeyInfo();
    resolve({
      protocol: socket.getProtocol(),
      keyExchange: info !== null && "name" in info ? (info.name ?? "") : "",
      certificateKey: keyOf(socket.getPeerX509Certificate()),
    });
    void socket.destroy();
  });
  void socket.once("error", reject);
  return await promise;
}

/** What the client offers, and the key exchange that it gets. NSA: only the hybrid one and P-384 (ADR-044). */
export const permittedGroups = {
  "X25519MLKEM768:P-384": "X25519MLKEM768",
  "P-384": "secp384r1",
  X25519: "refused",
  "P-256": "refused",
} as const;

/** Tries each offer of `permittedGroups`. The function gives the key exchange, or throws the error of the connection. */
export async function keyExchanges(tryOffer: (groups: string) => Promise<string>): Promise<Record<string, string>> {
  const results = await Promise.all(Object.keys(permittedGroups).map(async (groups) => {
    try {
      return [groups, await tryOffer(groups)] as const;
    } catch (error) {
      // Another error is no answer of the server to the offer.
      expect(String(error)).toMatch(/handshake failure/iu);
      return [groups, "refused"] as const;
    }
  }));
  return Object.fromEntries(results);
}
