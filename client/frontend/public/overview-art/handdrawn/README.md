# 首页手绘图标

范围：Full 与 Community 共用的公共静态资源。2026-10-25 用户确认手绘撞色方向后，以内置 imagegen 生成并提取透明图标；FFmpeg 仅按图标边界剪裁、缩放与导出 WebP。九张图片长边 320px，保留内部白色填充与外围 alpha。无需运行时依赖或外部图片请求。

用途仅限首页六项统计和 CPU、内存、磁盘卡片。图标是装饰插画，不能作为状态证据；状态灯、资源阈值、普通功能图标和字体仍由原组件控制。顶部统计使用低透明度、轻微虚化和径向遮罩融入右侧背景；系统资源使用左侧 28px 清晰图标，恢复原有整行数据和进度布局。远程设备品牌图片和默认 NAS 图片另行管理，不使用这组素材替代。

## 提示词与提取

生成模式：内置 imagegen。风格提示词：Original hand-drawn editorial pop-art computing icon family; slightly irregular fine black ink contours, hot pink #EF418A, turquoise #45C8BF, yellow #FFD800 and opaque white flat fills; small flat offset yellow silhouettes. No photorealistic rendering, bevels, glossy plastic, glass, emojis, logos or watermarks.

提取提示词：Preserve the approved nine icons' exact subjects, black pen outlines, pink/turquoise/yellow/white fills and imperfections. Remove title, labels, grid and card examples. Keep opaque white inside objects; surrounding background must have true transparent alpha. Separate complete silhouettes with transparent margins, no clipping, no fade at the asset stage.

| 文件 | 图形 |
| --- | --- |
| containers.webp | 粉色集装箱组合、青色门板与白色铭牌 |
| running.webp | 青色播放三角、手绘动势线 |
| stopped.webp | 粉色停止方框、白色中心与青色错位边缘 |
| images.webp | 粉框图片叠片、青色山形、黄色太阳 |
| volumes.webp | 白色/粉色堆叠数据卷、青色顶面 |
| networks.webp | 粉青屏幕节点、黄色中心与黑色连线 |
| cpu.webp | 青色芯片底板、粉色核心、黄色针脚 |
| memory.webp | 青色 DIMM、粉色芯片、黄色触点 |
| disk.webp | 粉色硬盘外壳、白色盘片、青色读写臂 |
