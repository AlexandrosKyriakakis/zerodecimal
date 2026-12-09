# Third-Party Notices

pgxdecimal is licensed under the MIT License (the `LICENSE` file at the
repository root, which the Go module zip carries). Its tests include data
derived from a third-party project, listed below with its original license.
This file ships inside the pgxdecimal module, so the notice travels with it.

---

## pgx — PostgreSQL NUMERIC test vectors

The vectors in `pgx_test.go` (`TestPgxEncoderVectors` and
`TestPgxDecoderDifferences`) are ported from the binary NUMERIC tests of
jackc/pgx v5 (`pgtype/numeric_test.go` and
`pgtype/numeric_malformed_test.go`, <https://github.com/jackc/pgx>). No pgx
code is copied into the library source; pgxdecimal depends on pgx as a
regular Go module.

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
