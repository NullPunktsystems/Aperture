#ifndef APERTURE_VK_ENGINE_H
#define APERTURE_VK_ENGINE_H

#include <stdint.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct VkEngine VkEngine;

typedef struct VkMeshVertex {
    float    px, py, pz;
    float    nx, ny, nz;
    float    r, g, b, a;
    float    met, rough, sp, scl;
    float    rr, rg, rb, rStr;
    uint32_t pickID;
} VkMeshVertex;

typedef struct VkLineVertex {
    float px, py, pz;
    float r, g, b, a;
    float fadeRadius;
} VkLineVertex;

typedef struct VkShaderBlobs {
    const uint32_t *bgVert;   size_t bgVertSize;
    const uint32_t *bgFrag;   size_t bgFragSize;
    const uint32_t *meshVert; size_t meshVertSize;
    const uint32_t *meshFrag; size_t meshFragSize;
    const uint32_t *lineVert; size_t lineVertSize;
    const uint32_t *lineFrag; size_t lineFragSize;
    const uint32_t *pickVert; size_t pickVertSize;
    const uint32_t *pickFrag; size_t pickFragSize;
} VkShaderBlobs;

typedef struct VkFrameParams {
    int   width;
    int   height;
    float mvp[16];
    float eyePos[4];
    float slicePlane[4];
    float wireColor[4];
    float bgTop[4];
    float bgMid[4];
    float bgBot[4];
    float gridCenter[4];
    int   sliceEnabled;
    int   colormapID;
    int   hasWire;
    int   skipTranslucentPick;
    int   darkTheme;
} VkFrameParams;

// Lifecycle
VkEngine* vk_engine_create(const VkShaderBlobs *shaders, char *errBuf, size_t errBufLen);
void      vk_engine_destroy(VkEngine *eng);

// Device metadata
const char* vk_engine_device_name(const VkEngine *eng);
const char* vk_engine_driver_info(const VkEngine *eng);
int         vk_engine_sample_count(const VkEngine *eng);

// Cached GPU buffer uploads (0-byte cost on camera-only frames)
int vk_engine_upload_scene(
    VkEngine *eng,
    const VkMeshVertex *opaqueVerts, size_t opaqueCount,
    const VkMeshVertex *wireVerts, size_t wireCount,
    const VkMeshVertex *translucentVerts, size_t translucentCount,
    const VkLineVertex *gridLines, size_t gridCount,
    const VkLineVertex *overlayLines, size_t overlayCount
);

int vk_engine_upload_gizmo(
    VkEngine *eng,
    const VkMeshVertex *gizmoVerts, size_t gizmoCount,
    const VkMeshVertex *gizmoPickVerts, size_t gizmoPickCount
);

// Render main 4x MSAA frame and copy RGBA8 directly into dstRGBA (size >= w*h*4)
int vk_engine_render(VkEngine *eng, const VkFrameParams *params, uint8_t *dstRGBA);

// Lazy hardware R32_UINT pick pass + single-pixel readback at (x, y)
int vk_engine_pick(VkEngine *eng, const VkFrameParams *params, int x, int y, uint32_t *outPickID);

// Single-pass hardware R32_UINT pick pass + sub-rectangle readback (size >= rw*rh uint32_t)
int vk_engine_pick_rect(VkEngine *eng, const VkFrameParams *params, int x0, int y0, int rw, int rh, uint32_t *outPickIDs);

#ifdef __cplusplus
}
#endif

#endif // APERTURE_VK_ENGINE_H
