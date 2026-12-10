#version 450

layout(push_constant) uniform MeshPC {
    mat4  mvp;
    vec4  eyePos;
    vec4  slicePlane;
    vec4  overrideColor;
    ivec4 flags; // x=sliceEnabled, y=colormapID (1=viridis,2=turbo,3=coolwarm,4=inferno), z=wireOverride, w=unused
} pc;

layout(location = 0) in vec3  vWorldPos;
layout(location = 1) in vec3  vNormal;
layout(location = 2) in vec4  vColor;
layout(location = 3) in vec4  vMat;
layout(location = 4) in vec4  vRim;
layout(location = 5) in float vClipDist;

layout(location = 0) out vec4 outColor;

vec3 evalViridis(float t) {
    t = clamp(t, 0.0, 1.0);
    const vec3 c0 = vec3(0.267, 0.005, 0.329);
    const vec3 c1 = vec3(0.229, 0.322, 0.546);
    const vec3 c2 = vec3(0.128, 0.567, 0.551);
    const vec3 c3 = vec3(0.369, 0.789, 0.383);
    const vec3 c4 = vec3(0.993, 0.906, 0.144);
    if (t < 0.25) return mix(c0, c1, t * 4.0);
    if (t < 0.50) return mix(c1, c2, (t - 0.25) * 4.0);
    if (t < 0.75) return mix(c2, c3, (t - 0.50) * 4.0);
    return mix(c3, c4, (t - 0.75) * 4.0);
}

vec3 evalTurbo(float t) {
    t = clamp(t, 0.0, 1.0);
    const vec3 c0 = vec3(0.190, 0.072, 0.232);
    const vec3 c1 = vec3(0.158, 0.459, 0.935);
    const vec3 c2 = vec3(0.105, 0.808, 0.690);
    const vec3 c3 = vec3(0.643, 0.969, 0.235);
    const vec3 c4 = vec3(0.988, 0.525, 0.145);
    const vec3 c5 = vec3(0.480, 0.016, 0.012);
    if (t < 0.20) return mix(c0, c1, t * 5.0);
    if (t < 0.40) return mix(c1, c2, (t - 0.20) * 5.0);
    if (t < 0.60) return mix(c2, c3, (t - 0.40) * 5.0);
    if (t < 0.80) return mix(c3, c4, (t - 0.60) * 5.0);
    return mix(c4, c5, (t - 0.80) * 5.0);
}

vec3 evalCoolwarm(float t) {
    t = clamp(t, 0.0, 1.0);
    const vec3 c0 = vec3(0.230, 0.299, 0.754);
    const vec3 c1 = vec3(0.553, 0.690, 0.996);
    const vec3 c2 = vec3(0.865, 0.865, 0.865);
    const vec3 c3 = vec3(0.957, 0.604, 0.482);
    const vec3 c4 = vec3(0.706, 0.016, 0.150);
    if (t < 0.25) return mix(c0, c1, t * 4.0);
    if (t < 0.50) return mix(c1, c2, (t - 0.25) * 4.0);
    if (t < 0.75) return mix(c2, c3, (t - 0.50) * 4.0);
    return mix(c3, c4, (t - 0.75) * 4.0);
}

vec3 evalInferno(float t) {
    t = clamp(t, 0.0, 1.0);
    const vec3 c0 = vec3(0.001, 0.000, 0.014);
    const vec3 c1 = vec3(0.341, 0.062, 0.429);
    const vec3 c2 = vec3(0.735, 0.216, 0.330);
    const vec3 c3 = vec3(0.978, 0.557, 0.035);
    const vec3 c4 = vec3(0.988, 0.998, 0.645);
    if (t < 0.25) return mix(c0, c1, t * 4.0);
    if (t < 0.50) return mix(c1, c2, (t - 0.25) * 4.0);
    if (t < 0.75) return mix(c2, c3, (t - 0.50) * 4.0);
    return mix(c3, c4, (t - 0.75) * 4.0);
}

vec3 evalColormap(int id, float t) {
    if (id == 2) return evalTurbo(t);
    if (id == 3) return evalCoolwarm(t);
    if (id == 4) return evalInferno(t);
    return evalViridis(t);
}

void main() {
    if (pc.flags.x != 0 && vClipDist < 0.0) {
        discard;
    }
    if (pc.flags.z != 0) {
        outColor = pc.overrideColor;
        return;
    }
    if (vMat.x < -1.5) {
        // Unlit translucent overlays (vortex sheet, Mach cone shells)
        outColor = vColor;
        return;
    }

    float nLen = length(vNormal);
    vec3 N = (nLen > 1e-5) ? (vNormal / nLen) : vec3(0.0, 0.0, 1.0);
    vec3 toEye = pc.eyePos.xyz - vWorldPos;
    float vLen = length(toEye);
    vec3 V = (vLen > 1e-5) ? (toEye / vLen) : vec3(0.0, 0.0, 1.0);
    float ndotv = dot(N, V);
    if (ndotv < 0.0) {
        N = -N;
        ndotv = -ndotv;
    }
    ndotv = clamp(ndotv, 0.0, 1.0);

    // 3-point industrial CAD studio lighting (warm key, cool fill, crisp top-back rim)
    const vec3 L0 = vec3(-0.3482,  0.4477,  0.8238);
    const vec3 L1 = vec3( 0.7171, -0.5976, -0.3586);
    const vec3 L2 = vec3( 0.3536,  0.3536,  0.8660);

    float diff0 = max(0.0, dot(N, L0));
    float diff1 = max(0.0, dot(N, L1));
    float diff2 = max(0.0, dot(N, L2));
    float hemi  = 0.5 + 0.5 * N.z;

    vec3 hRaw = L0 + V;
    float hLen = length(hRaw);
    vec3 H = (hLen > 1e-5) ? (hRaw / hLen) : N;
    float ndoth = max(0.0, dot(N, H));

    // Case 1: Smooth continuous Cp / RCS colormap
    if (pc.flags.y > 0) {
        vec3 raw = evalColormap(pc.flags.y, vMat.w);
        float shade = clamp(0.20 + 0.13 * hemi + 0.54 * diff0 + 0.16 * diff1 + 0.12 * diff2, 0.0, 1.0);
        float spec  = pow(ndoth, 36.0);
        float rim   = pow(1.0 - ndotv, 3.0);
        float lit   = 0.52 + 0.48 * shade;
        vec3 col    = raw * lit + vec3(0.188) * spec + vec3(0.071, 0.078, 0.094) * rim;
        outColor = vec4(clamp(col, 0.0, 1.0), vColor.a);
        return;
    }

    // Case 2: PBR livery material (metallic >= 0.0)
    if (vMat.x >= 0.0) {
        float metallic  = clamp(vMat.x, 0.0, 1.0);
        float roughness = clamp(vMat.y, 0.10, 0.96);
        float kd = 1.0 - 0.50 * metallic;
        float camFill = 0.18 * ndotv;
        float diffTerm = clamp(0.24 + 0.16 * hemi + 0.52 * diff0 + 0.22 * diff1 + 0.14 * diff2 + camFill, 0.0, 1.15) * kd;
        float shininess = min(128.0, 2.0 / (roughness * roughness) - 2.0);
        float spec = (ndoth > 1e-4) ? pow(ndoth, shininess) : 0.0;
        float specStrength = (0.28 + 0.72 * (1.0 - roughness)) * (0.45 + 0.85 * metallic);
        float fresnelPow = pow(1.0 - ndotv, 4.0);
        float f0 = 0.04 + 0.52 * metallic;
        float fresnel = (f0 + (1.0 - f0) * fresnelPow) * (0.35 + 0.45 * (1.0 - roughness));

        vec3 albedo = vColor.rgb;
        vec3 specCol = mix(vec3(1.0), albedo, metallic);
        vec3 rimCol  = mix(vec3(170.0, 185.0, 205.0) / 255.0, albedo, metallic);
        // Studio sky/horizon IBL bounce so dark metallic vertical/canted fins retain clear 3D form
        vec3 envBounce = mix(vec3(0.18, 0.21, 0.26), vec3(0.46, 0.52, 0.60), hemi) * (0.22 + 0.42 * metallic);
        vec3 col = albedo * (diffTerm + envBounce) + specCol * spec * specStrength + rimCol * fresnel * 0.38;
        if (vRim.a > 0.001) {
            float selRim = pow(1.0 - ndotv, 2.6);
            col += (vRim.rgb * vRim.a) * selRim;
        }
        outColor = vec4(clamp(col, 0.0, 1.0), vColor.a);
        return;
    }

    // Case 3: Studio CAD Metallic Phong + Fresnel silhouette rim (X-Ray, Hardware, Moving Parts, Matte)
    float studioShade = clamp(0.26 + 0.18 * hemi + 0.52 * diff0 + 0.16 * diff1 + 0.10 * diff2, 0.0, 1.0);
    float spec = pow(ndoth, 36.0);
    float rim  = pow(1.0 - ndotv, 3.0);
    float specMul = (vMat.z > 0.0) ? vMat.z : 1.0;

    vec3 col = vColor.rgb * studioShade
             + vec3(94.0, 96.0, 100.0) / 255.0 * specMul * spec
             + (vRim.rgb * vRim.a) * rim;

    // For translucent X-Ray ghost skin, boost alpha along silhouette edges for studio cutaway clarity
    float outAlpha = vColor.a;
    if (outAlpha < 0.35 && vRim.a > 0.5) {
        outAlpha = clamp(outAlpha + rim * 0.42, 0.0, 0.85);
    }
    outColor = vec4(clamp(col, 0.0, 1.0), outAlpha);
}
