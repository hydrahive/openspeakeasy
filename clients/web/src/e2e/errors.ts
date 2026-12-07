// Fehlerklasse der Client-Schnittstelle (Vertrag M2 Scheibe 1, Abschnitt „Client-Schnittstelle“).

export type E2EErrorCode = "bad_signature" | "rollback" | "account_key_changed" | "unknown_device" | "key_mismatch" | "storage" | "server";

export class E2EError extends Error {
  code: E2EErrorCode;
  constructor(code: E2EErrorCode, message: string) {
    super(message);
    this.code = code;
    this.name = "E2EError";
  }
}
