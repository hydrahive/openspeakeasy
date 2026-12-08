-- M2: Neu-Bindung eines bestehenden Geräts an eine neue Sitzung (Besitznachweis per Signatur über
-- eine sitzungsgebundene Challenge). Das Geheimnis für die Challenge gehört dem e2e-Dienst allein
-- (anders als der Server-Signaturschlüssel in server_keys, der internal/rooms gehört) — eine Zeile,
-- beim ersten Start erzeugt, wie server_keys es für internal/rooms vormacht.
CREATE TABLE e2e_bind_secrets (
    id     smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    secret bytea    NOT NULL CHECK (length(secret) = 32)
);
