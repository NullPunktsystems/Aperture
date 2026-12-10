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
        if (vRim.a > 0.001) {
            float selRim = pow(1.0 - ndotv, 2.6);
            col += (vRim.rgb * vRim.a) * selRim * 0.65;
        }
        outColor = vec4(clamp(col, 0.0, 1.0), vColor.a);
        return;
    }

    // Case 2: PBR livery material (metallic >= 0.0)
    if (vMat.x >= 0.0) {
        float metallic  = clamp(vMat.x, 0.0, 1.0);
        float roughness = clamp(vMat.y, 0.10, 0.96);
        float smooth1   = 1.0 - roughness;
        // Separate painted dielectrics (metallic <= 0.18) from bare metals so painted
        // skins stay clean diffuse+dielectric and never show fake metallic chrome bands.
        float metalFactor = smoothstep(0.18, 0.75, metallic);
        float kd = 1.0 - 0.65 * metalFactor;
        float diffTerm = clamp(0.22 + 0.14 * hemi + 0.46 * diff0 + 0.14 * diff1 + 0.08 * diff2 + 0.06 * ndotv, 0.0, 1.0) * kd;

        float shininess = mix(16.0, 128.0, smooth1 * smooth1);
        float spec = (ndoth > 1e-4) ? pow(ndoth, shininess) : 0.0;
        float specStrength = mix(0.06 + 0.16 * smooth1, 0.35 + 0.65 * smooth1, metalFactor);

        vec3 albedo = vColor.rgb;
        vec3 specCol = mix(vec3(1.0), albedo, metalFactor);

        // Dielectric grazing Fresnel is subtle neutral clearcoat; metallic reflection
        // uses view-reflected studio sky/ground only in proportion to metalFactor.
        float fresnelPow = pow(1.0 - ndotv, 5.0);
        float dielecFresnel = (0.04 * (1.0 - fresnelPow) + 0.22 * fresnelPow) * smooth1 * (1.0 - metalFactor);

        vec3 R = reflect(-V, N);
        float reflHemi = 0.5 + 0.5 * R.z;
        vec3 studioEnv = mix(vec3(0.16, 0.18, 0.21), vec3(0.52, 0.56, 0.62), reflHemi);
        float metalReflWeight = metalFactor * (0.24 + 0.52 * smooth1);
        float metalFresnel = (0.35 + 0.65 * fresnelPow) * metalReflWeight;

        vec3 neutralBounce = vec3(0.04, 0.04, 0.045) * hemi * (1.0 - metalFactor);
        vec3 col = albedo * (diffTerm + neutralBounce)
                 + specCol * spec * specStrength
                 + vec3(1.0) * dielecFresnel * 0.25
                 + mix(studioEnv, studioEnv * albedo, 0.65) * metalFresnel;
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
