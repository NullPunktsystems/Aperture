#version 450

layout(location = 0) out float vT;

void main() {
    // Fullscreen triangle covering [-1, 1] x [-1, 1] in Vulkan clip space (Y down)
    vec2 pos[3] = vec2[](
        vec2(-1.0, -1.0),
        vec2( 3.0, -1.0),
        vec2(-1.0,  3.0)
    );
    vec2 p = pos[gl_VertexIndex];
    gl_Position = vec4(p, 0.99999, 1.0);
    // Vulkan clip Y = -1 is top of image (t = 0), Y = +1 is bottom of image (t = 1).
    // Do not clamp here so vertex 2 (y = 3.0 -> vT = 2.0) interpolates to 1.0 at y = +1.0.
    vT = (p.y + 1.0) * 0.5;
}
