# 暗紫宇宙遗迹 · 资产和授权

当前镜头位于 `/campaign/ember-echo`。运行资源相对 `frontend/public/campaign/ember-echo/assets/`。浏览器只访问本地文件。原参考图仅用于视觉对照。未购买素材。

## 声音

以下三个 OpenGameArt 作品页均标注 [CC0](https://creativecommons.org/publicdomain/zero/1.0/)，允许商用、修改和再分发，无强制署名。仅在确认开启声音后加载本地 `audio/` 下的 32 kHz、16 位 FLAC，共约 1.35 MiB。

| 作品与作者 | 下载文件 | 本地版本和处理 |
| --- | --- | --- |
| [Whispers in the Fog](https://opengameart.org/content/whispers-in-the-fog) · Ruhinre | `whispers_in_the_fog.ogg` | `whispers.flac`，保留 15.36 秒立体声循环，调整首尾和电平 |
| [Magic Spell SFX](https://opengameart.org/content/magic-spell-sfx) · JaggedStone | `magical_1_0.ogg`、`magical_2.ogg`、`magical_3.ogg`、`magical_4.ogg`、`magical_5.ogg`、`magical_6_0.ogg`、`magical_7_0.ogg` | `wake`、`current`、`crest`、`lift`、`reveal`，降调、混响、叠加合成低频和风声，充能声循环 |
| [Door Lock Sounds](https://opengameart.org/content/door-lock-sounds) · Cough-E | `DoorLockSounds.zip` 内 `UnlockDoor.ogg`、`DoorLock.ogg`、`DoorOpen.ogg` | `clasp`、`lift`，截取机械声、调整速度并混入低频及混响 |

## 主要结构

[Blender 4.5.3 工程](ember-echo/Sanctum.blend) 和 [生成脚本](ember-echo/architecture.py) 是本项目制作的门廊、台阶、石柱和星盘浮雕。Blender 工程包含部件、烘焙灯和两张打包光照图。完整场景的摆放、PBR 绑定和最终光照由 Three.js 完成。以下为 Meshopt 压缩后的单件三角面数。

| 文件 | 面数 | 光照与材质 |
|---|---:|---|
| `models/sanctum/Sanctuary.glb` | 161,200 | 铺地、台阶、金属包边，`Sanctuary.jpg` 2048² |
| `models/sanctum/Sentinel.glb` | 16,984 | 分层石柱和柱冠，`Sentinel.jpg` 2048² |
| `models/sanctum/Astrolabe.glb` | 26,592 | 有厚度的镶边与星盘浮雕，使用实时照明 |
| `models/sanctum/Eclipse.glb` | 123,365 | [自制星蚀秘匣](ember-echo/chest-v1/Eclipse-rig.blend)，箱身、箱盖、锁盘、核心和左右锁扣共 6 个独立节点，顶点 AO 和实时照明 |

宝箱使用项目既有金属贴图。Blender 对六个部件分别做 16 条半球射线的短距离遮蔽采样，通过 GLB 的 `COLOR_0` 保存，避免把闭盖阴影烘入开盖状态。粒子、箱内流动纹理、核心及旋转环由本项目实时生成，未引入新外部素材。

两张图均由 Cycles 12 samples 烘焙漫反射直接光和间接光，不含基色。线性读取，使用 glTF `TEXCOORD_1`。石柱的局部光照在实例间共用，远处遗迹与岩体没有全局烘焙。实时阴影补充实例之间的遮挡。

## 外部模型

[模型多角度预览](ember-echo/model-previews.jpg) 包含筛选时保留的候选。下表各项按对应原作页面的 CC0 1.0 使用，可商用、修改和再分发，无需署名。Mint 的许可按单个作品记录。`-far` 表示固定远景用的减面版本。GLB 内含贴图，近景石材另外加载独立 PBR。

| 原始作品 | 下载与本地文件 | 规格及用途 |
|---|---|---|
| [Poly Haven Boulder 01](https://polyhaven.com/a/boulder_01) | `boulder_01_1k.gltf` → `models/scans/boulder_01.glb`、`boulder_01-far.glb` | 1K 基色、OpenGL 法线、ARM，42,978 / 9,592 面，浮岛、前景、远景岩基 |
| [Poly Haven Rock 07](https://polyhaven.com/a/rock_07) | `rock_07_1k.gltf` → `models/scans/rock_07.glb` | 1K 同上，5,640 面，碎岩与漂浮物 |
| [Mint Ancient Ruins](https://mint.gg/free-3d-models/ancient-ruins) | `models/ruins/ancient-ruins.glb`、`ancient-ruins-far.glb` | 2K 基色、法线、金属粗糙度，18,526 / 5,556 面，柱廊 |
| [Mint Ruined Gothic Abbey](https://mint.gg/free-3d-models/ruined-gothic-abbey) | `models/ruins/ruined-gothic-abbey.glb` → `ruined-gothic-abbey-far.glb` | 2K 同上，8,202 面，断墙 |
| [Mint Roman Aqueduct](https://mint.gg/free-3d-models/roman-aqueduct) | `models/ruins/roman-aqueduct.glb` → `roman-aqueduct-far.glb` | 2K 同上，7,758 面，远景桥拱 |
| [Mint Quartz Crystal Cluster](https://mint.gg/free-3d-models/quartz-crystal-cluster) | `models/ruins/quartz-crystal-cluster.glb` | 2K，18,982 面，保留基色与法线，使用紫色清漆材质和局部光 |

## 纹理、环境与解码器

[通道预览](ember-echo/material-previews.jpg)。下表 Poly Haven 与 ambientCG 条目均为 CC0，可商用、修改、再分发，免署名。参见 [Poly Haven 许可](https://polyhaven.com/license) 和 [ambientCG 许可](https://ambientcg.com/license)。

| 来源 | 文件与格式 | 说明 |
|---|---|---|
| [Poly Haven Dark Rock 02](https://polyhaven.com/a/dark_rock_02) | `textures/dark_rock_02/{color8k,color,normal,arm}.ktx2` | 8K Diffuse 由原始 `dark_rock_02_diff_8k.jpg` 编码。初始宽度至少 1200 且设备支持 8192 时启用。其余基色、GL 法线、ARM 为 4K |
| [Poly Haven Monastery Stone Floor](https://polyhaven.com/a/monastery_stone_floor) | `textures/monastery_stone_floor/{color,normal,arm}.ktx2` | 4K 地面与台阶。基色 sRGB，法线及 ARM 线性，R 遮蔽、G 粗糙度。石材 B 基本为零，使用独立美术参数。高度 JPG 仅作源文件 |
| [ambientCG Metal017](https://ambientcg.com/view?id=Metal017) | `Metal017_4K-JPG.zip` → `textures/Metal017/{color,normal,roughness,metalness}.jpg` | 4K 源缩至 2K，法线使用 NormalGL，铜金色由调色获得 |
| [ambientCG Metal046B](https://ambientcg.com/view?id=Metal046B) | `textures/Metal046B/color.jpg` | 4K 源缩至 2K，宝箱深色钢面基色 |
| [ambientCG Metal048C](https://ambientcg.com/view?id=Metal048C) | `textures/Metal048C/color.jpg` | 4K 源缩至 2K，宝箱金色浮雕基色 |
| [Poly Haven Studio Small 03](https://polyhaven.com/a/studio_small_03) | `hdri/studio_small_03.hdr` | Radiance 1024×512，用于 PMREM 环境反射 |
| [NASA / ESA / CSA / STScI，Cosmic Cliffs](https://science.nasa.gov/asset/webb/cosmic-cliffs-in-the-carina-nebula-nircam-image/) | `environment/carina-nebula-nasa.jpg` | 1920×1111。仅在中层取低频亮度，作为气体密度的辅助输入。保留图像来源，按 [NASA 媒体使用指引](https://www.nasa.gov/nasa-brand-center/images-and-media/) 使用，不暗示机构代言，不作为 CC0 素材包销售或单独再授权 |
| 项目生成 | `environment/perlin-worley-96.raw` | 96³ 单通道体积噪声，供星云、裂隙、体积光和地面共用 |
| [Basis Universal](https://github.com/BinomialLLC/basis_universal) | `basis/basis_transcoder.{js,wasm}` | 来自安装的 Three.js examples。Apache 2.0，保留说明及 `basis/LICENSE.txt` |

本次动态天空沿用本地纹理。星场、旋臂、透镜、裂隙、尘埃和光束均由项目内着色器生成，无额外下载、购买或在线依赖。录屏和截图在 [cosmos](ember-echo/cosmos/) 下，供验收使用，不随活动页面加载。

## 保留的候选，当前镜头不加载

- `models/ruins/` 中的 [ancient-egyptian-obelisk](https://mint.gg/free-3d-models/ancient-egyptian-obelisk)、[basalt-column-rock](https://mint.gg/free-3d-models/basalt-column-rock)、[castle-ruins](https://mint.gg/free-3d-models/castle-ruins)、[greek-marble-column](https://mint.gg/free-3d-models/greek-marble-column)、[stone-archway](https://mint.gg/free-3d-models/stone-archway)，同名 GLB，2K 内嵌材质，各作品标记 CC0。
- [Mountainside](https://polyhaven.com/a/mountainside) 1K glTF 转 `models/scans/mountainside.glb`。[Rock Boulder Cracked](https://polyhaven.com/a/rock_boulder_cracked) 与 [Volcanic Rock Tiles](https://polyhaven.com/a/volcanic_rock_tiles) 为同名小写下划线目录下 4K JPG，含基色、GL 法线、ARM、高度。均来自 Poly Haven，CC0。
- Metal046B、Metal048C 除基色以外的候选通道未加载。

[运行、镜头和实测记录](ember-echo/README.md)



## 活动介绍页字形

- Noto Serif SC 600 子集来自 [Google Fonts Noto Serif SC](https://fonts.google.com/noto/specimen/Noto+Serif+SC) 及 [Google Fonts 字库仓库](https://github.com/google/fonts/tree/main/ofl/notoserifsc)。本地文件 `frontend/public/campaign/ember-echo/assets/fonts/ember-noto-serif-sc-subset.woff2`，附带同目录 `OFL.txt`。SIL Open Font License 1.1 允许商业使用、修改和再分发；再分发时须保留授权条款。该字形用于常规介绍卡片标题及文案。
