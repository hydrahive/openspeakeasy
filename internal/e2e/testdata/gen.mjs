// Erzeugt echte MLS-KeyPackages (ts-mls 2.0.0, Ciphersuite 0x0001) als Testdaten für die Go-Tests
// von internal/e2e. Läuft einmalig von Hand, NICHT bei jedem Testlauf (das Repo braucht keine
// zusätzliche Node-Abhängigkeit, nur den schon vorhandenen Spike in _work/m2/spike/).
//
// Aufruf (aus _work/m2/spike/, node_modules liegt dort schon):
//   node ../../../../internal/e2e/testdata/gen.mjs
//
// Schreibt je Gerät:
//   device<N>.bin        roher Ed25519-Public-Key (32 Byte) - "device_key" im Vertrag
//   device<N>-priv.bin   roher Ed25519-Private-Key (32 Byte Seed) - NUR für Testsignaturen, nie
//                         echt genutzt, siehe README.md
//   device<N>-kp<M>.bin  eine MLSMessage (wire_format mls_key_package), TLS-kodiert, mit
//                         signature_key == device<N>.bin
//   device<N>-kp-bad-suite.bin  ein KeyPackage mit falscher Ciphersuite (0x0002) für den Negativtest
//
// Eigene Testdaten (keine MLS-WG-Testvektoren, kein Fremdcode): erzeugt mit ts-mls 2.0.0 (MIT-Lizenz,
// siehe THIRD_PARTY.md), enthält keine privaten Schlüssel, die der Server je sieht.
import { createPrivateKey, createPublicKey, generateKeyPairSync } from "node:crypto";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import {
  generateKeyPackageWithKey, getCiphersuiteImpl, defaultCredentialTypes, encode, mlsMessageEncoder,
  wireformats, protocolVersions, ciphersuites,
} from "ts-mls"

const OUT = join(dirname(fileURLToPath(import.meta.url)))
mkdirSync(OUT, { recursive: true })

const te = new TextEncoder()

// Ed25519-Schlüsselpaar über node:crypto erzeugen; roh (32 Byte) extrahieren, kompatibel mit
// Go crypto/ed25519 (PublicKey/PrivateKey sind dort auch rohe 32-Byte-Seeds/-Punkte).
function genEd25519() {
  const { publicKey, privateKey } = generateKeyPairSync("ed25519")
  const pubDer = publicKey.export({ type: "spki", format: "der" })
  const privDer = privateKey.export({ type: "pkcs8", format: "der" })
  return { pub: new Uint8Array(pubDer.subarray(pubDer.length - 32)), priv: new Uint8Array(privDer.subarray(privDer.length - 32)) }
}

async function main() {
  const impl = await getCiphersuiteImpl("MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519")

  for (let n = 0; n < 2; n++) {
    const { pub, priv } = genEd25519()
    writeFileSync(join(OUT, `device${n}.bin`), pub)
    writeFileSync(join(OUT, `device${n}-priv.bin`), priv)
    const sigKeyPair = { signKey: priv, publicKey: pub }

    for (let i = 0; i < 2; i++) {
      const cred = { credentialType: defaultCredentialTypes.basic, identity: te.encode(`device${n}`) }
      const { publicPackage } = await generateKeyPackageWithKey({ credential: cred, signatureKeyPair: sigKeyPair, cipherSuite: impl })
      const wire = { wireformat: wireformats.mls_key_package, keyPackage: publicPackage, version: protocolVersions.mls10 }
      const bytes = encode(mlsMessageEncoder, wire)
      writeFileSync(join(OUT, `device${n}-kp${i}.bin`), Buffer.from(bytes))
    }

    // Negativtest: falsche Ciphersuite (0x0002 statt 0x0001), sonst identischer, gültig geformter
    // Aufbau. Statt eine zweite (nicht installierte) Suite komplett zu erzeugen, wird nur das
    // cipher_suite-Feld der TLS-Bytes eines sonst gültigen KeyPackage umgeschrieben (Byte 6-7: nach
    // 2 Byte MLSMessage.version, 2 Byte wireformat, 2 Byte KeyPackageTBS.version) - genau das Feld,
    // das der Server prüfen soll, der Rest (Form, signature_key) bleibt unverändert gültig.
    const cred = { credentialType: defaultCredentialTypes.basic, identity: te.encode(`device${n}`) }
    const { publicPackage: kpForBadSuite } = await generateKeyPackageWithKey({ credential: cred, signatureKeyPair: sigKeyPair, cipherSuite: impl })
    const wireOk = { wireformat: wireformats.mls_key_package, keyPackage: kpForBadSuite, version: protocolVersions.mls10 }
    const bytesOk = Buffer.from(encode(mlsMessageEncoder, wireOk))
    const bytesBadSuite = Buffer.from(bytesOk)
    bytesBadSuite.writeUInt16BE(ciphersuites.MLS_128_DHKEMP256_AES128GCM_SHA256_P256, 6)
    writeFileSync(join(OUT, `device${n}-kp-bad-suite.bin`), bytesBadSuite)

    console.log(`device${n}: pub=${Buffer.from(pub).toString("base64url")} kp0 len=${bytesOk.length}`)
  }
}

main().catch((e) => { console.error(e); process.exit(1) })
