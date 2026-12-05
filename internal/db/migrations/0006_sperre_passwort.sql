-- Die Sperre zählt jetzt auch falsche Passwörter bei der Passwortänderung (Prüfbericht B2): neue Art 'password'.
-- Je Konto gezählt; Benutzername und die Kennung des Kontos stehen nur für die Sperre in der Tabelle und werden
-- nach einem Tag gelöscht (wie bei 'login' und 'register').
ALTER TABLE login_failures DROP CONSTRAINT login_failures_kind_check;
ALTER TABLE login_failures ADD CONSTRAINT login_failures_kind_check CHECK (kind IN ('login', 'register', 'password'));
