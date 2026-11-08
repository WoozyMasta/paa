// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

/*
Package texheaders reads and writes DayZ/Arma texHeaders.bin files.

The format stores texture metadata index entries
(path, color tags, mip descriptors, pax format, and suffix type).
The package provides stream/file APIs for decode/encode and a builder API
for creating texHeaders models from source .paa files.
*/
package texheaders
