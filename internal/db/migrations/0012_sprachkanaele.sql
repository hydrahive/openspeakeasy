-- M3 Scheibe 1: Offene Sprachkanäle (Vertrag docs/entwicklung/m3-s1-vertrag.md, Abschnitt 1).
-- Ein Sprachkanal ist ein Raum mit kind='voice'. Der CHECK aus Migration 0004 ist unbenannt
-- (Postgres vergibt automatisch "rooms_kind_check") und muss deshalb ersetzt werden, nicht nur
-- erweitert werden.
ALTER TABLE rooms DROP CONSTRAINT rooms_kind_check;
ALTER TABLE rooms ADD CONSTRAINT rooms_kind_check CHECK (kind IN ('room', 'dm', 'voice'));
