# Third-party notices

kuhl contains the modules below in its built binaries (`cmd/kuhl` and
`cmd/kpm`). The list is what the Go linker keeps: `go list -deps` over both
commands, read on 6 December 2026 and again on 10 December 2026 after the
SQLite shell joined the binary. Modules that only the build needs are not
listed, because they are not distributed.

Full licence texts live in each module's own directory; they are not copied
here, and this file does not replace them. Exception: the Apache-2.0 licence
text required for `github.com/google/pprof` and `github.com/tetratelabs/wazero`
is included in the repository at `licenses/Apache-2.0.txt` and reproduced at
the end of this file.

| Module | Version | Licence | Copyright |
| --- | --- | --- | --- |
| github.com/dop251/goja | v0.0.0-20261203221755-2444fb574d84 | MIT | Copyright (c) 2016 Dmitry Panov; Copyright (c) 2012 Robert Krimen |
| github.com/dop251/goja_nodejs | v0.0.0-20261204204235-85041cb04762 | MIT | Copyright (c) 2016 Dmitry Panov |
| internal/nodeurl (copy of goja_nodejs/url, same version, fixed in place; `internal/nodeurl/LICENSE`) | v0.0.0-20261204204235-85041cb04762 | MIT | Copyright (c) 2016 Dmitry Panov |
| github.com/dop251/base64dec | v0.0.0-20231022112746-c6c9f9a96217 | BSD 3-Clause | Copyright (c) 2023 Dmitry Panov; Copyright (c) 2009 The Go Authors |
| github.com/dlclark/regexp2/v2 | v2.11.0 | MIT | Copyright (c) Doug Clark |
| github.com/evanw/esbuild | v0.28.2 | MIT | Copyright (c) 2020 Evan Wallace |
| github.com/go-browserhttp/browserhttp | v0.2.0 | BSD 3-Clause | Copyright (c) 2026, the go-browserhttp/browserhttp authors |
| github.com/go-sourcemap/sourcemap | v2.1.4+incompatible | BSD 3-Clause | Copyright (c) 2016 The github.com/go-sourcemap/sourcemap Contributors |
| github.com/google/pprof | v0.0.0-20261202234627-4b15199a2382 | Apache-2.0 | Google LLC (the Apache text carries no separate copyright line) |
| github.com/refraction-networking/utls | v1.8.2 | BSD 3-Clause | Copyright (c) 2009 The Go Authors. All rights reserved. |
| github.com/tetratelabs/wazero | v1.12.0 | Apache-2.0 | Copyright 2020-2023 wazero authors (NOTICE file, see below) |
| github.com/andybalholm/brotli | v1.2.7 | BSD 3-Clause | Copyright (c) 2009, 2010, 2013-2016 by the Brotli Authors. |
| github.com/breml/rootcerts | v0.3.7 | BSD 2-Clause; embedded CA bundle MPL-2.0 (`LICENSE.certificates`) | Copyright (c) 2020, Lucas Bremgartner |
| github.com/klauspost/compress | v1.20.2 | BSD 3-Clause | Copyright (c) 2012 The Go Authors. All rights reserved.; Copyright (c) 2019 Klaus Post. All rights reserved. |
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
`licenses/Apache-2.0.txt`, reproduced below.

## Code copied between kuhl and suntoad

`internal/browser/cdp/ws.go` and `client.go` are copies of files from suntoad,
the same author, same licence (BSD 3-Clause). They are not a separate module
and not a third-party work; `internal/browser/cdp/COPIES.txt` records the
hashes, `scripts/cdp-sync.sh` keeps the two ends equal.

---

                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION

   1. Definitions.

      "License" shall mean the terms and conditions for use, reproduction,
      and distribution as defined by Sections 1 through 9 of this document.

      "Licensor" shall mean the copyright owner or entity authorized by
      the copyright owner that is granting the License.

      "Legal Entity" shall mean the union of the acting entity and all
      other entities that control, are controlled by, or are under common
      control with that entity. For the purposes of this definition,
      "control" means (i) the power, direct or indirect, to cause the
      direction or management of such entity, whether by contract or
      otherwise, or (ii) ownership of fifty percent (50%) or more of the
      outstanding shares, or (iii) beneficial ownership of such entity.

      "You" (or "Your") shall mean an individual or Legal Entity
      exercising permissions granted by this License.

      "Source" form shall mean the preferred form for making modifications,
      including but not limited to software source code, documentation
      source, and configuration files.

      "Object" form shall mean any form resulting from mechanical
      transformation or translation of a Source form, including but
      not limited to compiled object code, generated documentation,
      and conversions to other media types.

      "Work" shall mean the work of authorship, whether in Source or
      Object form, made available under the License, as indicated by a
      copyright notice that is included in or attached to the work
      (an example is provided in the Appendix below).

      "Derivative Works" shall mean any work, whether in Source or Object
      form, that is based on (or derived from) the Work and for which the
      editorial revisions, annotations, elaborations, or other modifications
      represent, as a whole, an original work of authorship. For the purposes
      of this License, Derivative Works shall not include works that remain
      separable from, or merely link (or bind by name) to the interfaces of,
      the Work and Derivative Works thereof.

      "Contribution" shall mean any work of authorship, including
      the original version of the Work and any modifications or additions
      to that Work or Derivative Works thereof, that is intentionally
      submitted to Licensor for inclusion in the Work by the copyright owner
      or by an individual or Legal Entity authorized to submit on behalf of
      the copyright owner. For the purposes of this definition, "submitted"
      means any form of electronic, verbal, or written communication sent
      to the Licensor or its representatives, including but not limited to
      communication on electronic mailing lists, source code control systems,
      and issue tracking systems that are managed by, or on behalf of, the
      Licensor for the purpose of discussing and improving the Work, but
      excluding communication that is conspicuously marked or otherwise
      designated in writing by the copyright owner as "Not a Contribution."

      "Contributor" shall mean Licensor and any individual or Legal Entity
      on behalf of whom a Contribution has been received by Licensor and
      subsequently incorporated within the Work.

   2. Grant of Copyright License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      copyright license to reproduce, prepare Derivative Works of,
      publicly display, publicly perform, sublicense, and distribute the
      Work and such Derivative Works in Source or Object form.

   3. Grant of Patent License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      (except as stated in this section) patent license to make, have made,
      use, offer to sell, sell, import, and otherwise transfer the Work,
      where such license applies only to those patent claims licensable
      by such Contributor that are necessarily infringed by their
      Contribution(s) alone or by combination of their Contribution(s)
      with the Work to which such Contribution(s) was submitted. If You
      institute patent litigation against any entity (including a
      cross-claim or counterclaim in a lawsuit) alleging that the Work
      or a Contribution incorporated within the Work constitutes direct
      or contributory patent infringement, then any patent licenses
      granted to You under this License for that Work shall terminate
      as of the date such litigation is filed.

   4. Redistribution. You may reproduce and distribute copies of the
      Work or Derivative Works thereof in any medium, with or without
      modifications, and in Source or Object form, provided that You
      meet the following conditions:

      (a) You must give any other recipients of the Work or
          Derivative Works a copy of this License; and

      (b) You must cause any modified files to carry prominent notices
          stating that You changed the files; and

      (c) You must retain, in the Source form of any Derivative Works
          that You distribute, all copyright, patent, trademark, and
          attribution notices from the Source form of the Work,
          excluding those notices that do not pertain to any part of
          the Derivative Works; and

      (d) If the Work includes a "NOTICE" text file as part of its
          distribution, then any Derivative Works that You distribute must
          include a readable copy of the attribution notices contained
          within such NOTICE file, excluding those notices that do not
          pertain to any part of the Derivative Works, in at least one
          of the following places: within a NOTICE text file distributed
          as part of the Derivative Works; within the Source form or
          documentation, if provided along with the Derivative Works; or,
          within a display generated by the Derivative Works, if and
          wherever such third-party notices normally appear. The contents
          of the NOTICE file are for informational purposes only and
          do not modify the License. You may add Your own attribution
          notices within Derivative Works that You distribute, alongside
          or as an addendum to the NOTICE text from the Work, provided
          that such additional attribution notices cannot be construed
          as modifying the License.

      You may add Your own copyright statement to Your modifications and
      may provide additional or different license terms and conditions
      for use, reproduction, or distribution of Your modifications, or
      for any such Derivative Works as a whole, provided Your use,
      reproduction, and distribution of the Work otherwise complies with
      the conditions stated in this License.

   5. Submission of Contributions. Unless You explicitly state otherwise,
      any Contribution intentionally submitted for inclusion in the Work
      by You to the Licensor shall be under the terms and conditions of
      this License, without any additional terms or conditions.
      Notwithstanding the above, nothing herein shall supersede or modify
      the terms of any separate license agreement you may have executed
      with Licensor regarding such Contributions.

   6. Trademarks. This License does not grant permission to use the trade
      names, trademarks, service marks, or product names of the Licensor,
      except as required for reasonable and customary use in describing the
      origin of the Work and reproducing the content of the NOTICE file.

   7. Disclaimer of Warranty. Unless required by applicable law or
      agreed to in writing, Licensor provides the Work (and each
      Contributor provides its Contributions) on an "AS IS" BASIS,
      WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or
      implied, including, without limitation, any warranties or conditions
      of TITLE, NON-INFRINGEMENT, MERCHANTABILITY, or FITNESS FOR A
      PARTICULAR PURPOSE. You are solely responsible for determining the
      appropriateness of using or redistributing the Work and assume any
      risks associated with Your exercise of permissions under this License.

   8. Limitation of Liability. In no event and under no legal theory,
      whether in tort (including negligence), contract, or otherwise,
      unless required by applicable law (such as deliberate and grossly
      negligent acts) or agreed to in writing, shall any Contributor be
      liable to You for damages, including any direct, indirect, special,
      incidental, or consequential damages of any character arising as a
      result of this License or out of the use or inability to use the
      Work (including but not limited to damages for loss of goodwill,
      work stoppage, computer failure or malfunction, or any and all
      other commercial damages or losses), even if such Contributor
      has been advised of the possibility of such damages.

   9. Accepting Warranty or Additional Liability. While redistributing
      the Work or Derivative Works thereof, You may choose to offer,
      and charge a fee for, acceptance of support, warranty, indemnity,
      or other liability obligations and/or rights consistent with this
      License. However, in accepting such obligations, You may act only
      on Your own behalf and on Your sole responsibility, not on behalf
      of any other Contributor, and only if You agree to indemnify,
      defend, and hold each Contributor harmless for any liability
      incurred by, or claims asserted against, such Contributor by reason
      of your accepting any such warranty or additional liability.

   END OF TERMS AND CONDITIONS

   APPENDIX: How to apply the Apache License to your work.

      To apply the Apache License to your work, attach the following
      boilerplate notice, with the fields enclosed by brackets "[]"
      replaced with your own identifying information. (Don't include
      the brackets!)  The text should be enclosed in the appropriate
      comment syntax for the file format. We also recommend that a
      file or class name and description of purpose be included on the
      same "printed page" as the copyright notice for easier
      identification within third-party archives.

   Copyright 2020-2023 wazero authors

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
