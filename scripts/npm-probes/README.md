# npm-Probes

Kleine Skripte, mit denen ein echtes npm-Paket unter kuhl geladen und benutzt
wird. Sie stammen aus der Erprobung vom 6. Dezember 2026 (dreizehn Pakete aus
der Registry) und sind als Vorlage für neue Paketprüfungen gedacht.

Voraussetzung: ein Verzeichnis mit `node_modules`, in dem die Pakete liegen,
und die Skripte daneben. Beispiel:

    mkdir -p /tmp/npmprobe && cd /tmp/npmprobe
    npm install --no-save semver js-yaml glob lodash dotenv chalk@4 \
        csv-parse jsonwebtoken fast-glob
    cp "$(git -C <kuhl-checkout> rev-parse --show-toplevel)/scripts/npm-probes/"*.js .
    <kuhl-checkout>/bin/kuhl probe_func.js
    node probe_func.js          # gleiche Zeilen erwartet

- `probe_load.js <paket>`: lädt ein Paket und meldet, was zurückkommt.
  Der generische Einstieg, auch für ein einzelnes Paket.
- `probe_func.js`: semver, js-yaml, glob, lodash, dotenv, je eine Funktion.
- `probe_func3.js`: chalk 4 und csv-parse/sync.
- `probe_semver.js`, `probe_yaml.js`, `probe_glob.js`: einzelne Pakete.
- `bruno_like.js`: Bruno-förmiges Skript (HMAC-Signatur, HS256-JWT von Hand,
  chai-Assertions), braucht crypto-js und chai.

Die Pakete selbst gehören nicht ins Repo; der npm-Cache auf dieser Maschine
hält die Tarballs, `npm install` geht also auch ohne Netz.
