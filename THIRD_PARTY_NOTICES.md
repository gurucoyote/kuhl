# Third-party notices

kuhl contains the modules below in its built binaries (`cmd/kuhl` and
`cmd/kpm`). The list is what the Go linker keeps: `go list -deps` over both
commands, read on 6 December 2026 and again on 10 December 2026 after the
SQLite shell joined the binary. Modules that only the build needs are not
listed, because they are not distributed.

Full licence texts live in each module's own directory; they are not copied
here, and this file does not replace them. Exception: the Apache-2.0 licence
text required for `github.com/google/pprof` and `github.com/tetratelabs/wazero`
is included in the repository at `licenses/Apache-2.0.txt`.

| Module | Version | Licence | Copyright |
| --- | --- | --- | --- |
| github.com/dop251/goja | v0.0.0-20261203221755-2444fb574d84 | MIT | Copyright (c) 2016 Dmitry Panov; Copyright (c) 2012 Robert Krimen |
| github.com/dop251/goja_nodejs | v0.0.0-20261204204235-85041cb04762 | MIT | Copyright (c) 2016 Dmitry Panov |
| github.com/dop251/base64dec | v0.0.0-20231022112746-c6c9f9a96217 | BSD 3-Clause | Copyright (c) 2023 Dmitry Panov; Copyright (c) 2009 The Go Authors |
| github.com/dlclark/regexp2/v2 | v2.11.0 | MIT | Copyright (c) Doug Clark |
| github.com/evanw/esbuild | v0.28.2 | MIT | Copyright (c) 2020 Evan Wallace |
| github.com/go-browserhttp/browserhttp | v0.2.0 | BSD 3-Clause | Copyright (c) 2026, the go-browserhttp/browserhttp authors |
| github.com/go-sourcemap/sourcemap | v2.1.4+incompatible | BSD 3-Clause | Copyright (c) 2016 The github.com/go-sourcemap/sourcemap Contributors |
| github.com/google/pprof | v0.0.0-20261202234627-4b15199a2382 | Apache-2.0 | Google LLC (the Apache text carries no separate copyright line) |
| github.com/refraction-networking/utls | v1.8.2 | BSD 3-Clause | Copyright (c) 2009 The Go Authors. All rights reserved. |
| github.com/tetratelabs/wazero | v1.12.0 | Apache-2.0 | Copyright 2020-2023 wazero authors (NOTICE file, see below) |
| github.com/andybalholm/brotli | v1.0.6 | BSD 3-Clause | Copyright (c) 2009, 2010, 2013-2016 by the Brotli Authors. |
| github.com/breml/rootcerts | v0.3.7 | BSD 2-Clause; embedded CA bundle MPL-2.0 (`LICENSE.certificates`) | Copyright (c) 2020, Lucas Bremgartner |
| github.com/klauspost/compress | v1.17.4 | BSD 3-Clause | Copyright (c) 2012 The Go Authors. All rights reserved.; Copyright (c) 2019 Klaus Post. All rights reserved. |
| golang.org/x/crypto | v0.60.0 | BSD 3-Clause | Copyright 2009 The Go Authors |
| golang.org/x/net | v0.64.0 | BSD 3-Clause | Copyright 2009 The Go Authors |
| golang.org/x/sys | v0.50.0 | BSD 3-Clause | Copyright 2009 The Go Authors |
| golang.org/x/text | v0.44.0 | BSD 3-Clause | Copyright 2009 The Go Authors |
| modernc.org/sqlite | v1.64.0 | BSD 3-Clause | Copyright (c) 2017 The Sqlite Authors |
| modernc.org/libc | v1.80.1 | BSD 3-Clause | Copyright (c) 2017 The Libc Authors |
| modernc.org/mathutil | v1.7.1 | BSD 3-Clause | Copyright (c) 2014 The mathutil Authors |
| modernc.org/memory | v1.12.1 | BSD 3-Clause | Copyright (c) 2017 The Memory Authors |

`modernc.org/sqlite` carries the SQLite amalgamation (public domain, see
`LICENSE-SQLITE` in the module) and sqlite-vec (MIT, `LICENSE-SQLITE_VEC`);
`modernc.org/memory` carries Go and mmap-go parts under their own licences
(`LICENSE-GO`, `LICENSE-MMAP-GO`). The full texts ship in each module directory.

`github.com/tetratelabs/wazero` ships an Apache-2.0 NOTICE, carried here:

    wazero
    Copyright 2020-2023 wazero authors

The Apache License 2.0 text that applies to `wazero` and `google/pprof` is
`licenses/Apache-2.0.txt`.

## Code copied between kuhl and suntoad

`internal/browser/cdp/ws.go` and `client.go` are copies of files from suntoad,
the same author, same licence (BSD 3-Clause). They are not a separate module
and not a third-party work; `internal/browser/cdp/COPIES.txt` records the
hashes, `scripts/cdp-sync.sh` keeps the two ends equal.
