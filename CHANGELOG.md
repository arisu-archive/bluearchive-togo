# Changelog

## [1.10.0](https://github.com/arisu-archive/bluearchive-togo/compare/v1.9.1...v1.10.0) (2026-12-29)


### Features

* **memorypack:** support unmanaged private fields and opaque collection elements ([1a9dd32](https://github.com/arisu-archive/bluearchive-togo/commit/1a9dd32f5432210cde1495d10e1f3efba9bdc870))
* **memorypack:** support unmanaged private fields and opaque collection elements ([aa8a537](https://github.com/arisu-archive/bluearchive-togo/commit/aa8a537caa8d8e4cb0417da04878fcde80e1201f))

## [1.9.1](https://github.com/arisu-archive/bluearchive-togo/compare/v1.9.0...v1.9.1) (2026-12-25)


### Bug Fixes

* **resolver:** find types in the order of C# instead of guessing by name ([309aee7](https://github.com/arisu-archive/bluearchive-togo/commit/309aee79d6af593de3bd3dd76f6173a9d08e9f8a))
* **resolver:** find types in the order of C# instead of guessing by name ([30b8a8a](https://github.com/arisu-archive/bluearchive-togo/commit/30b8a8a942c9b1f7ec3bccca5d667a6ce5fb426e))

## [1.9.0](https://github.com/arisu-archive/bluearchive-togo/compare/v1.8.0...v1.9.0) (2026-12-16)


### Features

* add python type mapper and converters ([ccbfd9c](https://github.com/arisu-archive/bluearchive-togo/commit/ccbfd9cfc376511eac506ee23a73bc42aab9b976))
* **generator:** add go-memorypack target and root-closure resolution ([ef5fc13](https://github.com/arisu-archive/bluearchive-togo/commit/ef5fc1357a18664765b9914289f4d10b42080a01))
* **generator:** add Python and MemoryPack backends ([#27](https://github.com/arisu-archive/bluearchive-togo/issues/27)) ([590f06b](https://github.com/arisu-archive/bluearchive-togo/commit/590f06b86d645403b5bee02d8226fb03a99a3b3f))
* **generator:** generate MemoryPack Go models from selected C# roots ([cfefebc](https://github.com/arisu-archive/bluearchive-togo/commit/cfefebcfa371e76f0cef366c1fbeba2203daf112))
* **generator:** share schema across backends ([9230862](https://github.com/arisu-archive/bluearchive-togo/commit/923086212b92cb5ae120501a9a2a8f99380bc1d2))


### Bug Fixes

* **generator:** address round-1 review findings for go-memorypack ([f05303a](https://github.com/arisu-archive/bluearchive-togo/commit/f05303a54da6f31d947c29789696f9db7dddc2e3))
* **resolver:** skip Il2Cpp formatter helpers under --namespace in go-memorypack mode ([747bddd](https://github.com/arisu-archive/bluearchive-togo/commit/747bddde3d6226aa9943fa7a0e1e171847125604))
* **schema:** infer leading unbacked getter order on DiffableCs MemoryPack structs ([3837faf](https://github.com/arisu-archive/bluearchive-togo/commit/3837fafd39036f5489bcd2a63996d4d409b94df5))
* **schema:** recover leading read-only properties in grouped DiffableCs structs ([8e317dc](https://github.com/arisu-archive/bluearchive-togo/commit/8e317dcd52ffafdbe9607593d509c6d198557bee))
