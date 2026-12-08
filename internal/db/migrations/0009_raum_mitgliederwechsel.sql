-- M2 Scheibe 3: Mitgliederwechsel in verschlüsselten privaten Räumen (ADR 0016, Vertrag M2 S3).
ALTER TABLE mls_groups ADD COLUMN acked_member_seq bigint NOT NULL DEFAULT 0;
