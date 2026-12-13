# VanillaAPI

VanillaAPI 是基于 [sub2api](https://github.com/Wei-Shaw/sub2api) 的 AI API 网关，用于分发上游订阅额度，并代理 OpenAI、Anthropic 和 Gemini 兼容接口。

## 容器镜像

- [Docker Hub](https://hub.docker.com/r/lorikein12138/vanilla-api) 和 [GitHub Container Registry](https://github.com/Lorikein12138/VanillaAPI/pkgs/container/vanilla-api) 提供 `X.Y.Z-rN` 格式的版本镜像。
- 推送到 `main` 时，GitHub Actions 向两个仓库发布 `main` 镜像。推送 `vX.Y.Z-rN` 标签时发布对应的 `X.Y.Z-rN` 镜像。每次发布仅构建一次，推送后核对两个仓库的镜像摘要。
- GHCR 使用工作流自带的 `GITHUB_TOKEN`。Docker Hub 使用仓库 Actions Secret `DOCKERHUB_TOKEN`，需要 `lorikein12138` 的镜像读写权限。

项目许可见 [LICENSE](LICENSE)。
