# Overview illustration assets

Current selected statistics/resource family: [`handdrawn/`](handdrawn/README.md), approved on 2026-10-25. The earlier 3D alternatives below are no longer used by those nine cards. `nas-generic.webp` remains the independent fallback for remote-device artwork.

Scope: public artwork shared by Full and Community. Created for TRADIS with the built-in imagegen tool on 2026-10-25. These are decorative bitmap illustrations, not vendor logos, device identity, or status evidence. Existing UI icons and fonts are unchanged outside the requested Overview statistics and resources.

The selected originals remain in Codex generated images. The committed WebP exports preserve alpha, are 480px wide, and total approximately 300 KB; they are served locally. Only output-size/format compression was applied, with FFmpeg; integration cropping/fading is CSS, so every illustration remains an independent file. No runtime image-generation dependency or model API is needed.

## Prompt set

Common direction: one premium compact isometric 3D product-render asset, saturated cyan/cobalt/mint/pink/charged yellow accents, crisp white/silver bevels, soft short contact shadow, clear entire silhouette with transparent margins. True alpha background. No text, numbers, vendor logos, watermark, emoji, flat outline symbol or surrounding UI.

| File | Subject added to the common prompt |
| --- | --- |
| containers.webp | Three interlocking modular software-container cubes, cyan/cobalt with charged-yellow insets |
| running.webp | Emerald glass play triangle, white platform, small server cubes and short activity wave |
| stopped.webp | Bubblegum/coral rounded stop square on white base, small mint cubes; no alarm/cross |
| images.webp | Overlapping yellow/pink/white image tiles with raised cyan sun and lavender mountain relief, small blue package cube |
| volumes.webp | Turquoise/mint data-storage cylinders, white rims and yellow status details |
| networks.webp | Central cyan router cube and three white connected nodes with blue/pink/yellow faces |
| cpu.webp | Blue processor die, silver-white frame, gold contacts and small cyan circuit traces |
| memory.webp | Two staggered mint/teal DIMM memory modules, blue chips and gold contact teeth |
| disk.webp | Silver hard disk with cyan/blue reflective platter and a small gold arm |
| nas-generic.webp | Unbranded silver-white four-bay desktop NAS, charcoal drive trays and tiny turquoise LEDs; unknown-brand fallback only |

The palette belongs to the illustration layer. Primary theme selection, success/warning/error indicators, text contrast and dark surfaces remain controlled by existing semantic roles.
