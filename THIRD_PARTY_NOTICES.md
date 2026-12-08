# Third-party notices

`gap` is built from the Go standard library and the modules below: every module in the build list (`go list -m all`) that this module needs. Versions are the ones that list reports. Each license is the one shipped with that module version. The Go standard library ships under the [Go license](#go-license), the BSD notice at `go/LICENSE` in the Go 1.26.7 distribution that `go.mod` requires.

The [potion-base-8M](#potion-base-8m) model weights are not in the binary or the release archive. `gap reindex` downloads them at runtime.

## Go modules

| Module | Version | License |
| --- | --- | --- |
| charm.land/bubbles/v2 | v2.2.1 | MIT |
| charm.land/bubbletea/v2 | v2.1.1 | MIT |
| charm.land/fang/v2 | v2.0.1 | MIT |
| charm.land/huh/v2 | v2.0.3 | MIT |
| charm.land/lipgloss/v2 | v2.1.0 | MIT |
| cloud.google.com/go/compute/metadata | v0.3.0 | Apache-2.0 |
| github.com/MakeNowJust/heredoc | v1.0.0 | MIT |
| github.com/atotto/clipboard | v0.1.4 | BSD-3-Clause |
| github.com/aymanbagabas/go-udiff | v0.4.1 | MIT and BSD-3-Clause |
| github.com/bits-and-blooms/bitset | v1.24.6 | BSD-3-Clause |
| github.com/catppuccin/go | v0.2.0 | MIT |
| github.com/charmbracelet/colorprofile | v0.4.3 | MIT |
| github.com/charmbracelet/harmonica | v0.2.0 | MIT |
| github.com/charmbracelet/ultraviolet | v0.0.0-20261008173134-6b8d4baf91b4 | MIT |
| github.com/charmbracelet/x/ansi | v0.11.9 | MIT |
| github.com/charmbracelet/x/conpty | v0.1.1 | MIT |
| github.com/charmbracelet/x/errors | v0.0.0-20240508181413-e8d8b6e2de86 | MIT |
| github.com/charmbracelet/x/exp/charmtone | v0.0.0-20250603201427-c31516f43444 | MIT |
| github.com/charmbracelet/x/exp/golden | v0.0.0-20250806222409-83e3a29d542f | MIT |
| github.com/charmbracelet/x/exp/ordered | v0.1.0 | MIT |
| github.com/charmbracelet/x/exp/strings | v0.0.0-20240722160745-212f7b056ed0 | MIT |
| github.com/charmbracelet/x/term | v0.2.2 | MIT |
| github.com/charmbracelet/x/termios | v0.1.1 | MIT |
| github.com/charmbracelet/x/vt | v0.1.0 | MIT |
| github.com/charmbracelet/x/windows | v0.2.2 | MIT |
| github.com/charmbracelet/x/xpty | v0.1.3 | MIT |
| github.com/clipperhouse/displaywidth | v0.11.0 | MIT |
| github.com/clipperhouse/stringish | v0.1.1 | MIT |
| github.com/clipperhouse/uax29/v2 | v2.7.0 | MIT |
| github.com/cpuguy83/go-md2man/v2 | v2.0.6 | MIT |
| github.com/creack/pty | v1.1.24 | MIT |
| github.com/davecgh/go-spew | v1.1.1 | ISC |
| github.com/dustin/go-humanize | v1.0.1 | MIT |
| github.com/golang-jwt/jwt/v5 | v5.3.1 | MIT |
| github.com/google/go-cmp | v0.7.0 | BSD-3-Clause |
| github.com/google/jsonschema-go | v0.4.3 | MIT |
| github.com/inconshreveable/mousetrap | v1.1.0 | Apache-2.0 |
| github.com/lucasb-eyer/go-colorful | v1.4.1 | MIT |
| github.com/mattn/go-runewidth | v0.0.30 | MIT |
| github.com/mitchellh/hashstructure/v2 | v2.0.2 | MIT |
| github.com/modelcontextprotocol/go-sdk | v1.9.0 | Apache-2.0 and MIT |
| github.com/muesli/cancelreader | v0.2.2 | MIT |
| github.com/muesli/mango | v0.1.0 | MIT |
| github.com/muesli/mango-cobra | v1.2.0 | MIT |
| github.com/muesli/mango-pflag | v0.1.0 | MIT |
| github.com/muesli/roff | v0.1.0 | MIT |
| github.com/nlpodyssey/safetensors | v0.0.0-20250209183917-bfb01cc25f7c | BSD-2-Clause |
| github.com/pmezard/go-difflib | v1.0.0 | BSD-3-Clause |
| github.com/richardwooding/bm25 | v0.2.0 | MIT |
| github.com/rivo/uniseg | v0.4.7 | MIT |
| github.com/russross/blackfriday/v2 | v2.1.0 | BSD-2-Clause |
| github.com/sahilm/fuzzy | v0.1.3 | MIT |
| github.com/segmentio/asm | v1.1.3 | MIT |
| github.com/segmentio/encoding | v0.5.4 | MIT |
| github.com/spf13/cobra | v1.9.1 | Apache-2.0 |
| github.com/spf13/pflag | v1.0.6 | BSD-3-Clause |
| github.com/stretchr/testify | v1.11.1 | MIT |
| github.com/trengrj/go-potion | v0.2.0 | MIT |
| github.com/xo/terminfo | v1.0.0 | MIT |
| github.com/yosida95/uritemplate/v3 | v3.0.2 | BSD-3-Clause |
| go.yaml.in/yaml/v3 | v3.0.6 | MIT and Apache-2.0 |
| golang.org/x/exp | v0.0.0-20231006140011-7918f672742d | BSD-3-Clause |
| golang.org/x/mod | v0.43.0 | BSD-3-Clause |
| golang.org/x/oauth2 | v0.35.0 | BSD-3-Clause |
| golang.org/x/sync | v0.22.0 | BSD-3-Clause |
| golang.org/x/sys | v0.47.0 | BSD-3-Clause |
| golang.org/x/text | v0.25.0 | BSD-3-Clause |
| golang.org/x/time | v0.15.0 | BSD-3-Clause |
| golang.org/x/tools | v0.52.0 | BSD-3-Clause |
| gopkg.in/check.v1 | v0.0.0-20161208181325-20d25e280405 | BSD-2-Clause |
| gopkg.in/yaml.v3 | v3.0.1 | MIT and Apache-2.0 |

`github.com/aymanbagabas/go-udiff` ships both licenses. `github.com/modelcontextprotocol/go-sdk` is moving from MIT to Apache-2.0: code whose authors agreed is Apache-2.0, and code that stays under its original MIT grant stays MIT. `go.yaml.in/yaml/v3` and `gopkg.in/yaml.v3` keep the MIT license on the files ported from libyaml and the Apache-2.0 license on the rest. Both ship this NOTICE:

```
Copyright 2011-2016 Canonical Ltd.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
```

The text of each license follows. Where a module ships its own copy of a license, that copy governs it. The copyright notice for that module is listed below and stays attached to the license text.

## Copyright notices

Each line is the copyright notice shipped with that module version.

- `charm.land/bubbles/v2` v2.2.1: Copyright (c) 2020-2026 Charmbracelet, Inc.
- `charm.land/bubbletea/v2` v2.1.1: Copyright (c) 2020-2026 Charmbracelet, Inc.
- `charm.land/fang/v2` v2.0.1: Copyright (c) 2024-2026 Charmbracelet, Inc
- `charm.land/huh/v2` v2.0.3: Copyright (c) 2023–2026 Charm
- `charm.land/lipgloss/v2` v2.1.0: Copyright (c) 2021-2026 Charmbracelet, Inc.
- `cloud.google.com/go/compute/metadata` v0.3.0: Copyright 2014 Google LLC.
- `github.com/MakeNowJust/heredoc` v1.0.0: Copyright (c) 2014-2019 TSUYUSATO Kitsune
- `github.com/atotto/clipboard` v0.1.4: Copyright (c) 2013 Ato Araki. All rights reserved.
- `github.com/aymanbagabas/go-udiff` v0.4.1: Copyright (c) 2009 The Go Authors. All rights reserved.; Copyright (c) 2023 Ayman Bagabas
- `github.com/bits-and-blooms/bitset` v1.24.6: Copyright (c) 2014 the bitset authors. All rights reserved.
- `github.com/catppuccin/go` v0.2.0: Copyright (c) 2021 Catppuccin
- `github.com/charmbracelet/colorprofile` v0.4.3: Copyright (c) 2020-2024 Charmbracelet, Inc
- `github.com/charmbracelet/harmonica` v0.2.0: Copyright (c) 2021 Charmbracelet, Inc.
- `github.com/charmbracelet/ultraviolet` v0.0.0-20261008173134-6b8d4baf91b4: Copyright (c) 2025 Charmbracelet, Inc
- `github.com/charmbracelet/x/ansi` v0.11.9: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/conpty` v0.1.1: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/errors` v0.0.0-20240508181413-e8d8b6e2de86: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/exp/charmtone` v0.0.0-20250603201427-c31516f43444: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/exp/golden` v0.0.0-20250806222409-83e3a29d542f: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/exp/ordered` v0.1.0: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/exp/strings` v0.0.0-20240722160745-212f7b056ed0: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/term` v0.2.2: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/termios` v0.1.1: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/vt` v0.1.0: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/windows` v0.2.2: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/charmbracelet/x/xpty` v0.1.3: Copyright (c) 2023 Charmbracelet, Inc.
- `github.com/clipperhouse/displaywidth` v0.11.0: Copyright (c) 2025 Matt Sherman
- `github.com/clipperhouse/stringish` v0.1.1: Copyright (c) 2025 Matt Sherman
- `github.com/clipperhouse/uax29/v2` v2.7.0: Copyright (c) 2020 Matt Sherman
- `github.com/cpuguy83/go-md2man/v2` v2.0.6: Copyright (c) 2014 Brian Goff
- `github.com/creack/pty` v1.1.24: Copyright (c) 2011 Keith Rarick
- `github.com/davecgh/go-spew` v1.1.1: Copyright (c) 2012-2016 Dave Collins <dave@davec.name>
- `github.com/dustin/go-humanize` v1.0.1: Copyright (c) 2005-2008  Dustin Sallings <dustin@spy.net>
- `github.com/golang-jwt/jwt/v5` v5.3.1: Copyright (c) 2012 Dave Grijalva; Copyright (c) 2021 golang-jwt maintainers
- `github.com/google/go-cmp` v0.7.0: Copyright (c) 2017 The Go Authors. All rights reserved.
- `github.com/google/jsonschema-go` v0.4.3: Copyright (c) 2025 JSON Schema Go Project Authors
- `github.com/inconshreveable/mousetrap` v1.1.0: Copyright 2022 Alan Shreve (@inconshreveable)
- `github.com/lucasb-eyer/go-colorful` v1.4.1: Copyright (c) 2013 Lucas Beyer
- `github.com/mattn/go-runewidth` v0.0.30: Copyright (c) 2016 Yasuhiro Matsumoto
- `github.com/mitchellh/hashstructure/v2` v2.0.2: Copyright (c) 2016 Mitchell Hashimoto
- `github.com/modelcontextprotocol/go-sdk` v1.9.0: Copyright (c) 2024-2025 Model Context Protocol a Series of LF Projects, LLC.; Copyright 2025 The Go MCP SDK Authors. All rights reserved.
- `github.com/muesli/cancelreader` v0.2.2: Copyright (c) 2022 Erik Geiser and Christian Muehlhaeuser
- `github.com/muesli/mango` v0.1.0: Copyright (c) 2022 Christian Muehlhaeuser
- `github.com/muesli/mango-cobra` v1.2.0: Copyright (c) 2022 Christian Muehlhaeuser
- `github.com/muesli/mango-pflag` v0.1.0: Copyright (c) 2022 Christian Muehlhaeuser
- `github.com/muesli/roff` v0.1.0: Copyright (c) 2022 Christian Muehlhaeuser
- `github.com/nlpodyssey/safetensors` v0.0.0-20250209183917-bfb01cc25f7c: Copyright (c) 2023, The NLP Odyssey Authors
- `github.com/pmezard/go-difflib` v1.0.0: Copyright (c) 2013, Patrick Mezard
- `github.com/richardwooding/bm25` v0.2.0: Copyright (c) 2026 Richard Wooding
- `github.com/rivo/uniseg` v0.4.7: Copyright (c) 2019 Oliver Kuederle
- `github.com/russross/blackfriday/v2` v2.1.0: Copyright © 2011 Russ Ross
- `github.com/sahilm/fuzzy` v0.1.3: Copyright (c) 2017 Sahil Muthoo
- `github.com/segmentio/asm` v1.1.3: Copyright (c) 2021 Segment
- `github.com/segmentio/encoding` v0.5.4: Copyright (c) 2019 Segment.io, Inc.
- `github.com/spf13/cobra` v1.9.1: Copyright 2013-2023 The Cobra Authors
- `github.com/spf13/pflag` v1.0.6: Copyright (c) 2012 Alex Ogier. All rights reserved.; Copyright (c) 2012 The Go Authors. All rights reserved.
- `github.com/stretchr/testify` v1.11.1: Copyright (c) 2012-2020 Mat Ryer, Tyler Bunnell and contributors.
- `github.com/trengrj/go-potion` v0.2.0: Copyright (c) 2026 John Trengrove
- `github.com/xo/terminfo` v1.0.0: Copyright (c) 2016 Anmol Sethi
- `github.com/yosida95/uritemplate/v3` v3.0.2: Copyright (C) 2016, Kohei YOSHIDA <https://yosida95.com/>. All rights reserved.
- `go.yaml.in/yaml/v3` v3.0.6: Copyright (c) 2006-2010 Kirill Simonov; Copyright (c) 2006-2011 Kirill Simonov; Copyright 2011-2016 Canonical Ltd.; Copyright (c) 2011-2019 Canonical Ltd
- `golang.org/x/exp` v0.0.0-20231006140011-7918f672742d: Copyright (c) 2009 The Go Authors. All rights reserved.
- `golang.org/x/mod` v0.43.0: Copyright 2009 The Go Authors.
- `golang.org/x/oauth2` v0.35.0: Copyright 2009 The Go Authors.
- `golang.org/x/sync` v0.22.0: Copyright 2009 The Go Authors.
- `golang.org/x/sys` v0.47.0: Copyright 2009 The Go Authors.
- `golang.org/x/text` v0.25.0: Copyright 2009 The Go Authors.
- `golang.org/x/time` v0.15.0: Copyright 2009 The Go Authors.
- `golang.org/x/tools` v0.52.0: Copyright 2009 The Go Authors.; Copyright 2020 The Go Authors. All rights reserved.
- `gopkg.in/check.v1` v0.0.0-20161208181325-20d25e280405: Copyright (c) 2010-2013 Gustavo Niemeyer <gustavo@niemeyer.net>
- `gopkg.in/yaml.v3` v3.0.1: Copyright (c) 2006-2010 Kirill Simonov; Copyright (c) 2006-2011 Kirill Simonov; Copyright 2011-2016 Canonical Ltd.; Copyright (c) 2011-2019 Canonical Ltd


## MIT License

Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files (the "Software"), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.

## BSD licenses

Each BSD module ships its own license text. That copy governs it. The wording is not shared: the non-endorsement clause names a different party in each one, and the two-clause licenses omit that clause.

### `github.com/atotto/clipboard` v0.1.4

```
Copyright (c) 2013 Ato Araki. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of @atotto. nor the names of its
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

### `github.com/aymanbagabas/go-udiff` v0.4.1 and `golang.org/x/exp` v0.0.0-20231006140011-7918f672742d

```
Copyright (c) 2009 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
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

### `github.com/bits-and-blooms/bitset` v1.24.6

```
Copyright (c) 2014 the bitset authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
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

### `github.com/google/go-cmp` v0.7.0

```
Copyright (c) 2017 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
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

### `github.com/pmezard/go-difflib` v1.0.0

```
Copyright (c) 2013, Patrick Mezard
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

    Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
    Redistributions in binary form must reproduce the above copyright
notice, this list of conditions and the following disclaimer in the
documentation and/or other materials provided with the distribution.
    The names of its contributors may not be used to endorse or promote
products derived from this software without specific prior written
permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS
IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED
TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A
PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED
TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### `github.com/spf13/pflag` v1.0.6

```
Copyright (c) 2012 Alex Ogier. All rights reserved.
Copyright (c) 2012 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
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

### `github.com/yosida95/uritemplate/v3` v3.0.2

```
Copyright (C) 2016, Kohei YOSHIDA <https://yosida95.com/>. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

    * Redistributions of source code must retain the above copyright
      notice, this list of conditions and the following disclaimer.
    * Redistributions in binary form must reproduce the above copyright
      notice, this list of conditions and the following disclaimer in the
      documentation and/or other materials provided with the distribution.
    * Neither the name of the copyright holder nor the names of its
      contributors may be used to endorse or promote products derived from
      this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### `golang.org/x/mod` v0.43.0, `golang.org/x/oauth2` v0.35.0, `golang.org/x/sync` v0.22.0, `golang.org/x/sys` v0.47.0, `golang.org/x/text` v0.25.0, `golang.org/x/time` v0.15.0, and `golang.org/x/tools` v0.52.0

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

### `github.com/nlpodyssey/safetensors` v0.0.0-20250209183917-bfb01cc25f7c

```
BSD 2-Clause License

Copyright (c) 2023, The NLP Odyssey Authors
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### `github.com/russross/blackfriday/v2` v2.1.0

```
Blackfriday is distributed under the Simplified BSD License:

> Copyright © 2011 Russ Ross
> All rights reserved.
>
> Redistribution and use in source and binary forms, with or without
> modification, are permitted provided that the following conditions
> are met:
>
> 1.  Redistributions of source code must retain the above copyright
>     notice, this list of conditions and the following disclaimer.
>
> 2.  Redistributions in binary form must reproduce the above
>     copyright notice, this list of conditions and the following
>     disclaimer in the documentation and/or other materials provided with
>     the distribution.
>
> THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
> "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
> LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS
> FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE
> COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT,
> INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING,
> BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES;
> LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
> CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT
> LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN
> ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
> POSSIBILITY OF SUCH DAMAGE.
```

### `gopkg.in/check.v1` v0.0.0-20161208181325-20d25e280405

```
Gocheck - A rich testing framework for Go
 
Copyright (c) 2010-2013 Gustavo Niemeyer <gustavo@niemeyer.net>

All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met: 

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer. 
2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution. 

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND
ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED
WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT OWNER OR CONTRIBUTORS BE LIABLE FOR
ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES
(INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES;
LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND
ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

## Apache-2.0

The Apache-2.0 modules use this license in full:

```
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
```

## ISC License

Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that the above copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

## Go license

The Go standard library and toolchain, Go 1.26.7. Source: the `go/LICENSE` file in that distribution, also published at <https://go.dev/LICENSE>.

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

## potion-base-8M

`gap reindex` downloads the [potion-base-8M](https://huggingface.co/minishlab/potion-base-8M) static embedding model (revision `bf8b056651a2c21b8d2565580b8569da283cab23`, `model.safetensors` and `tokenizer.json`) into `~/.gap/models/BASE8M`. The weights are MIT licensed by their authors and are not shipped with `gap`. `gap find` and `gap sync` never download them.
