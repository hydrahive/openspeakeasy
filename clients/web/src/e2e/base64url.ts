// Binärfelder laut Vertrag (M2 Scheibe 1): immer base64url OHNE Auffüllung (RFC 4648 §5). Eigenständige,
// kleine Implementierung ohne zusätzliche Abhängigkeit (nur dieser Ordner importiert ts-mls, der Rest des
// Clients kennt nur die Schnittstelle in index.ts).

/** Kodiert Bytes als base64url ohne `=`-Auffüllung. */
export function toBase64Url(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]!);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Dekodiert base64url (mit oder ohne Auffüllung) zu Bytes. */
export function fromBase64Url(s: string): Uint8Array {
  const b64 = s.replace(/-/g, "+").replace(/_/g, "/");
  const pad = b64.length % 4 === 0 ? "" : "=".repeat(4 - (b64.length % 4));
  const binary = atob(b64 + pad);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}
