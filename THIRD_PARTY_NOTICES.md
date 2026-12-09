# Third-Party Notices

zerodecimal is licensed under the [MIT License](LICENSE). It includes source
code derived from third-party projects, listed below with their original
licenses. These notices satisfy the attribution conditions of those licenses.

---

## The Go standard library — `dbox.go`

`dbox.go` (shortest binary-to-decimal digit generation) is ported from the Go
1.26 standard library's `internal/strconv/ftoadbox.go` and `internal/strconv/math.go`.
Go is distributed under the following BSD 3-Clause license:

```
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### Dragonbox (algorithm credit)

The Go code above implements the Dragonbox algorithm by Junekey Jeon. Our
`dbox.go` is ported from Go's independent reimplementation, not from the
original C++ — so the Go BSD license above governs the code. The original work
is credited here for completeness: <https://github.com/jk-jeon/dragonbox>.

---

## pgx — PostgreSQL NUMERIC test vectors

`TestParsePgNumericPgxVectors` in `pgnumeric_test.go` and the vectors in
`pgxdecimal/pgx_test.go` are ported from the binary NUMERIC tests of jackc/pgx
v5 (`pgtype/numeric_test.go` and `pgtype/numeric_malformed_test.go`,
<https://github.com/jackc/pgx>). No pgx code is copied into either module's
library source; `pgxdecimal` depends on pgx as a regular Go module and
carries this notice in its own `pgxdecimal/THIRD_PARTY_NOTICES.md`.

pgx is distributed under the following MIT license:

```
Copyright (c) 2013-2021 Jack Christensen

MIT License

Permission is hereby granted, free of charge, to any person obtaining
a copy of this software and associated documentation files (the
"Software"), to deal in the Software without restriction, including
without limitation the rights to use, copy, modify, merge, publish,
distribute, sublicense, and/or sell copies of the Software, and to
permit persons to whom the Software is furnished to do so, subject to
the following conditions:

The above copyright notice and this permission notice shall be
included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,
EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND
NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE
LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION
OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION
WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
```
