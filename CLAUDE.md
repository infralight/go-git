# go-git

## Project Overview
Fork of go-git - Pure Go git implementation library. Highly extensible git library supporting low-level (plumbing) and high-level (porcelain) operations.

## Architecture
- **Language**: Pure Go
- **Type**: Git implementation library
- **Storage**: In-memory, filesystem, custom via Storer interface

## Features
- Complete git implementation in Go
- Plumbing (low-level) operations
- Porcelain (high-level) operations
- Multiple storage backends
- Idiomatic Go API

## Usage
Manipulate git repositories programmatically:
- Clone, commit, push, pull
- Branch and tag management
- Object storage access
- Custom implementations via interfaces

## Upstream
Fork of [go-git/go-git](https://github.com/go-git/go-git)

**Notable Users**: Keybase, Gitea, Pulumi

## Purpose
Used by Firefly for:
- VCS integration
- Repository operations
- Git-based workflows
- Code analysis

## Status
Active fork - upstream maintained by individual contributors and gitsight company.

## Related
- **codify**: IaC generation with git integration
- **flywheel-provider-github**: GitHub integration
- VCS operations in Firefly platform
