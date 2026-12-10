#version 450

layout(push_constant) uniform LinePC {
    mat4 mvp;
    vec4 gridCenter;
    vec4 slicePlane;
} pc;

layout(location = 0) in vec3  vWorldPos;
layout(location = 1) in vec4  vColor;
layout(location = 2) in float vFadeRadius;

layout(location = 0) out vec4 outColor;

void main() {
    vec4 col = vColor;
    if (vFadeRadius > 0.0) {
        float d = length(vWorldPos.xy - pc.gridCenter.xy);
        float fade = 1.0 - smoothstep(vFadeRadius * 0.45, vFadeRadius, d);
        col.a *= fade;
        if (col.a <= 0.005) {
            discard;
        }
    }
    outColor = col;
}
