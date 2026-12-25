# v2node

> **Tsubasa 非商业实验分支**：本分支包含 Tsubasa 源码（PolyForm Noncommercial 1.0.0；仅非商业用途，并非开放源码许可证）。原 v2node 文件仍按 MPL 2.0 授权；Tsubasa 目录保留其自身 LICENSE / NOTICE。任何商业使用须另行取得 Tsubasa 作者许可。本分支尚未与真实 V2Board 新接口及实际 Yamabiko 客户端验收，不可直接生产上线。节点契约及安装说明：[docs/TSUBASA.zh-CN.md](docs/TSUBASA.zh-CN.md)。
A v2board backend base on moddified xray-core.
一个基于修改版xray内核的V2board节点服务端。

**注意： 本项目需要搭配[修改版V2board](https://github.com/wyx2685/v2board)**

## 软件安装

### 一键安装

```
wget -N https://raw.githubusercontent.com/wyx2685/v2node/master/script/install.sh && bash install.sh
```

## 构建
``` bash
GOEXPERIMENT=jsonv2 go build -v -o build_assets/v2node -trimpath -ldflags "-X 'github.com/wyx2685/v2node/cmd.version=$version' -s -w -buildid="
```

## Stars 增长记录

[![Stargazers over time](https://starchart.cc/wyx2685/v2node.svg?variant=adaptive)](https://starchart.cc/wyx2685/v2node)
