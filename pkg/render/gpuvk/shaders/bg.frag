#version 450

layout(push_constant) uniform BgPC {
    vec4 topColor;
    vec4 botColor;
} pc;

layout(location = 0) in float vT;
layout(location = 0) out vec4 outColor;

void main() {
    vec3 col = mix(pc.topColor.rgb, pc.botColor.rgb, clamp(vT, 0.0, 1.0));
    // Subtle blue-noise-style hash dither to eliminate 8-bit gradient banding
    float n = fract(sin(dot(gl_FragCoord.xy, vec2(12.9898, 78.233))) * 43758.5453);
    col += (n - 0.5) / 255.0;
    outColor = vec4(clamp(col, 0.0, 1.0), 1.0);
}
