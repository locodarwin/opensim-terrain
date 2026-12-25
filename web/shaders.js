// What the graphics card runs. Places are metres east and north; see view.js.

import { RANGE } from './tiles.js';

export const heightLookup = /* glsl */`
  uniform highp sampler2D heights;
  uniform float size;   // metres along a side
  uniform float texel;  // metres between heights
  float lookUp(highp sampler2D map, vec2 p) {
    vec2 t = clamp(p / texel, vec2(0.0), vec2(textureSize(map, 0) - 1));
    ivec2 a = ivec2(t), b = min(a + 1, textureSize(map, 0) - 1);
    vec2 f = t - vec2(a);
    return mix(
      mix(texelFetch(map, a, 0).r, texelFetch(map, ivec2(b.x, a.y), 0).r, f.x),
      mix(texelFetch(map, ivec2(a.x, b.y), 0).r, texelFetch(map, b, 0).r, f.x), f.y);
  }
  float heightAt(vec2 p) { return lookUp(heights, p); }`;

// Light, the same for everything.
export const lighting = /* glsl */`
  uniform vec3 sunDir;
  uniform vec3 sunLight;
  uniform vec3 underLight;
  uniform vec3 overLight;
  uniform vec3 horizon;
  uniform vec3 zenith;
  uniform float night;
  uniform highp sampler2D shade; // how high the shadow reaches
  uniform bool shadows;
  uniform vec3 cameraAt;

  // How much sun gets to a place at some height.
  float sunAt(vec2 p, float h, float size) {
    if (!shadows) return 1.0;
    float s = float(textureSize(shade, 0).x), step = size / s;
    vec2 t = clamp(p / step, vec2(0.0), vec2(s - 1.0));
    ivec2 a = ivec2(t), b = min(a + 1, int(s) - 1);
    vec2 f = t - vec2(a);
    vec4 d = h - vec4(texelFetch(shade, a, 0).r, texelFetch(shade, ivec2(b.x, a.y), 0).r, texelFetch(shade, ivec2(a.x, b.y), 0).r, texelFetch(shade, b, 0).r);
    d = smoothstep(vec4(-0.3 - 0.3 * step), vec4(0.0), d + 0.1 * step);
    return mix(mix(d.x, d.y, f.x), mix(d.z, d.w, f.x), f.y);
  }
  vec3 lightOn(vec3 n, float sun) {
    return sunLight * max(dot(n, sunDir), 0.0) * sun + mix(underLight, overLight, n.z);
  }
  vec3 skyAt(vec3 d) {
    vec3 c = mix(horizon, zenith, pow(clamp(d.z, 0.0, 1.0), 0.55));
    float s = dot(d, sunDir);
    vec3 glow = sunLight * sunLight * 1.8;
    c += glow * (0.10 * pow(max(s, 0.0), 6.0) + 0.5 * pow(max(s, 0.0), 300.0)) * step(-0.02, d.z);
    return c + glow * 4.0 * smoothstep(0.99965, 0.9998, s) * smoothstep(-0.01, 0.01, d.z);
  }`;

export const groundVertex = /* glsl */`
  ${heightLookup}
  uniform vec3 eye;
  uniform vec2 origin;    // where this piece of ground is, from the map's south-west corner
  uniform bvec2 mirrored; // whether its heights run the other way
  in vec3 tile; // metres east, metres north, cell size
  out vec2 ground;
  void main() {
    vec2 grid = position.xy;
    vec2 p = tile.xy + grid * tile.z;
    float reach = length(vec3(p + origin - eye.xy, eye.z)) / (${RANGE.toFixed(1)} * tile.z);
    p -= fract(grid * 0.5) * 2.0 * tile.z * clamp(reach * 4.0 - 3.0, 0.0, 1.0);
    p = min(p, size);
    ground = vec2(mirrored.x ? size - p.x : p.x, mirrored.y ? size - p.y : p.y);
    vec2 at = p + origin;
    gl_Position = projectionMatrix * viewMatrix * vec4(at.x, heightAt(ground), -at.y, 1.0);
  }`;

export const groundFragment = /* glsl */`
  ${heightLookup}
  ${lighting}
  uniform highp sampler2DArray soils; // the four ground textures
  uniform vec4 soilLow;   // for the corners: south-west, north-west, south-east, north-east
  uniform vec4 soilSpan;
  uniform bool flipped;   // this is the picture in the water: leave out what is under it
  uniform bvec2 mirrored;
  uniform float aside;    // 1 for ground that isn't part of the map
  uniform float water;
  uniform float snow; // metres above the water where it starts
  uniform vec4 brush; // east, north, radius (0 for none), inner edge from 0 to 1
  uniform bool square;
  uniform float turn; // of a square brush, in radians
  uniform vec3 mark;  // a second outline: east, north, radius
  uniform highp sampler2D change; // metres raised or lowered, for comparing
  uniform float scale; // metres of change with the strongest colour; 0 when not comparing
  uniform highp sampler2D areas; // for each metre, 1 if selected plus 2 if protected
  uniform int tint;       // 0 as it would look, 1 by height, 2 by steepness, 3 with ground textures
  uniform vec2 span;      // the lowest and highest place
  uniform float contours; // metres from one to the next; 0 for none
  uniform vec3 grids;     // which to draw: 256, 16 and 4 m
  uniform vec2 steep;     // degrees that are too steep to build on and to walk; 0 for neither
  uniform int marks; // how to show them: 0 not at all, 1 by outline, 2 filled in
  in vec2 ground;
  out vec4 color;
  float speckle(vec2 p) { // cheap variation so slopes don't look painted
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3.0 - 2.0 * f);
    #define H(o) fract(sin(dot(i + o, vec2(127.1, 311.7))) * 43758.5453)
    return mix(mix(H(vec2(0, 0)), H(vec2(1, 0)), f.x), mix(H(vec2(0, 1)), H(vec2(1, 1)), f.x), f.y);
  }
  int areaAt(vec2 p) {
    return int(texelFetch(areas, clamp(ivec2(p + 0.5), ivec2(0), textureSize(areas, 0) - 1), 0).r * 255.0 + 0.5);
  }
  // How much of a pixel is on a line, where lines are at whole values of v.
  float lineAt(float v, float width) {
    float f = fwidth(v);
    if (f < 1e-6) return 0.0;
    return (1.0 - smoothstep(width - 0.5, width + 0.5, abs(fract(v - 0.5) - 0.5) / f)) * (1.0 - smoothstep(0.15, 0.4, f));
  }
  float gridAt(float every, float width) {
    return max(lineAt(ground.x / every, width), lineAt(ground.y / every, width));
  }
  vec3 ramp(vec3 a, vec3 b, vec3 c, float t) { return t < 0.5 ? mix(a, b, t * 2.0) : mix(b, c, t * 2.0 - 1.0); }
  float corners(vec4 v, vec2 at) { return mix(mix(v.x, v.z, at.x), mix(v.y, v.w, at.x), at.y); }

  // The four textures, one over another by height with some noise, as viewers
  // do it.
  vec3 soil(vec2 p, float h) {
    float stir = (speckle(p / 22.1) - 0.5) * 16.0 + (speckle(p / 4.92) - 0.5) * 4.0 + (speckle(p / 2.46 + 9.0) - 0.5) * 2.0;
    float v = clamp((h + stir - corners(soilLow, p / size)) * 4.0 / max(corners(soilSpan, p / size), 0.01), 0.0, 3.0);
    vec2 uv = p / 12.0;
    float low = min(2.0, floor(v));
    return mix(texture(soils, vec3(uv, low)).rgb, texture(soils, vec3(uv, low + 1.0)).rgb, v - low);
  }
  void main() {
    float h = heightAt(ground), above = h - water;
    if (flipped && above < -0.4) discard;
    // Measure the slope over at least one pixel, so distant ground doesn't shimmer.
    float e = max(texel, 0.5 * length(fwidth(ground)));
    vec2 lo = max(ground - e, 0.0), hi = min(ground + e, size - texel);
    vec3 n = normalize(vec3(
      (heightAt(vec2(lo.x, ground.y)) - heightAt(vec2(hi.x, ground.y))) / max(hi.x - lo.x, texel),
      (heightAt(vec2(ground.x, lo.y)) - heightAt(vec2(ground.x, hi.y))) / max(hi.y - lo.y, texel),
      1.0));
    float vary = speckle(ground / 23.0) * 0.6 + speckle(ground / 5.0) * 0.4 - 0.5;
    float slope = 1.0 - n.z;

    vec3 c;
    if (tint == 3) c = soil(ground, h);
    else {
      c = mix(vec3(0.27, 0.39, 0.15), vec3(0.41, 0.47, 0.21), smoothstep(5.0, 90.0, above + vary * 40.0));
      c = mix(c, vec3(0.43, 0.40, 0.36) * (1.0 + vary * 0.25), smoothstep(0.13, 0.32, slope + vary * 0.08));
      c = mix(c, vec3(0.92, 0.94, 0.97), smoothstep(snow, snow + 40.0, above + vary * 40.0) * (1.0 - smoothstep(0.3, 0.5, slope)));
      c = mix(vec3(0.74, 0.67, 0.48), c, smoothstep(1.0, 3.5, above + vary * 2.0));
      // Grain that only shows from close by.
      float near = 1.0 - smoothstep(0.02, 0.35, length(fwidth(ground)));
      if (near > 0.0) c *= 1.0 + near * (0.24 * (speckle(ground * 1.7) - 0.5) + 0.22 * (speckle(ground * 6.3) - 0.5));
    }
    c *= mix(1.0, 0.45, smoothstep(0.0, -25.0, above));

    float degreesUp = degrees(acos(clamp(n.z, 0.0, 1.0)));
    if (tint == 1) {
      c = above < 0.0 ? ramp(vec3(0.875, 0.910, 0.933), vec3(0.318, 0.612, 0.929), vec3(0.055, 0.239, 0.494), clamp(above / min(-0.01, span.x - water), 0.0, 1.0))
        : ramp(vec3(0.953, 0.925, 0.875), vec3(0.867, 0.506, 0.212), vec3(0.341, 0.125, 0.039), clamp(above / max(0.01, span.y - water), 0.0, 1.0));
    } else if (tint == 2) {
      c = ramp(vec3(0.969, 0.918, 0.851), vec3(0.867, 0.506, 0.212), vec3(0.341, 0.125, 0.039), clamp(degreesUp / 60.0, 0.0, 1.0));
    }

    if (scale > 0.0) {
      float d = lookUp(change, ground);
      c = vec3(0.62);
      if (abs(d) >= 0.01) c = mix(c, d > 0.0 ? vec3(0.93, 0.36, 0.06) : vec3(0.08, 0.36, 0.86), 0.35 + 0.65 * min(1.0, abs(d) / scale));
    }

    vec3 facing = vec3(mirrored.x ? -n.x : n.x, mirrored.y ? -n.y : n.y, n.z);
    vec3 light = lightOn(facing, mirrored.x || mirrored.y ? 1.0 : sunAt(ground, h, size));
    // Colours that mean something have to match their key at any hour.
    if (tint == 1 || tint == 2 || scale > 0.0) light = mix(vec3(0.27) + 0.8 * max(dot(n, normalize(vec3(-0.62, -0.32, 0.72))), 0.0), vec3(1.0), scale > 0.0 ? 0.0 : 0.72);
    c *= c * light * light;
    if (steep.x > 0.0 && above >= 0.0 && degreesUp > min(steep.x, steep.y)) {
      c = mix(min(c, vec3(0.35)), degreesUp > steep.y ? vec3(0.72, 0.045, 0.047) : vec3(0.965, 0.45, 0.007), 0.62);
    }
    if (contours > 0.0) {
      float v = h / contours;
      float l = max(lineAt(v, 0.6) * 0.55, lineAt(v / 5.0, 1.1) * 0.8); // every fifth is stronger
      c = mix(c, vec3(0.02), l);
    }
    if (grids.z > 0.0) c = mix(c, vec3(1.0), 0.28 * gridAt(4.0, 0.5));
    if (grids.y > 0.0) c = mix(c, vec3(1.0), 0.5 * gridAt(16.0, 0.6));
    if (grids.x > 0.0) c = mix(c, vec3(1.0, 0.83, 0.12), 0.95 * gridAt(256.0, 1.2));
    if (aside > 0.0) c = mix(c, horizon, 0.42); // paler than the map
    else {
      if (marks > 0) {
        int a = areaAt(ground);
        float w = max(0.5, length(fwidth(ground)));
        int around = (a ^ areaAt(ground + vec2(w, 0))) | (a ^ areaAt(ground - vec2(w, 0))) | (a ^ areaAt(ground + vec2(0, w))) | (a ^ areaAt(ground - vec2(0, w)));
        float dash = mod(gl_FragCoord.x + gl_FragCoord.y, 12.0);
        if ((a & 2) != 0 && dash < 2.5) c = mix(c, vec3(0.86, 0.13, 0.10), marks == 2 ? 0.75 : 0.4);
        if (marks == 2 && (a & 1) != 0) c = mix(c, vec3(1.0, 0.80, 0.16), 0.38);
        if ((around & 2) != 0) c = vec3(0.86, 0.13, 0.10);
        if ((around & 1) != 0) c = dash < 6.0 ? vec3(1.0, 0.92, 0.45) : vec3(0.12);
      }
      if (brush.z > 0.0) {
        vec2 q = (ground - brush.xy) / brush.z;
        q = mat2(cos(turn), sin(turn), -sin(turn), cos(turn)) * q;
        float d = square ? max(abs(q.x), abs(q.y)) : length(q);
        float pixel = max(fwidth(d), 1e-5);
        float ring = abs(d - 1.0) / pixel, inner = abs(d - brush.w) / pixel;
        if (pixel > 0.34) ring = inner = 9.0; // a hill's silhouette, not the outline
        c = mix(c, vec3(0.0), 0.55 * (1.0 - smoothstep(2.0, 3.2, ring)));
        c = mix(c, vec3(1.0), 1.0 - smoothstep(0.8, 1.8, ring));
        if (brush.w > 0.02 && brush.w < 0.98) c = mix(c, vec3(1.0), 0.45 * (1.0 - smoothstep(0.4, 1.2, inner)));
      }
      if (mark.z > 0.0) {
        float d = length(ground - mark.xy) / mark.z, pixel = max(fwidth(d), 1e-5);
        float ring = pixel > 0.34 ? 9.0 : min(abs(d - 1.0), d) / pixel;
        c = mix(c, vec3(0.0), 0.55 * (1.0 - smoothstep(2.0, 3.2, ring)));
        c = mix(c, vec3(1.0, 0.72, 0.05), 1.0 - smoothstep(0.8, 1.8, ring));
      }
    }
    color = linearToOutputTexel(vec4(c, 1.0));
  }`;

// The sky fills whatever nothing else covers.
export const skyVertex = /* glsl */`
  out vec3 way;
  void main() {
    vec4 far = inverse(projectionMatrix) * vec4(position.xy, 1.0, 1.0);
    vec3 d = (inverse(viewMatrix) * vec4(far.xyz, 0.0)).xyz;
    way = vec3(d.x, -d.z, d.y);
    gl_Position = vec4(position.xy, 1.0, 1.0);
  }`;
export const skyFragment = /* glsl */`
  ${lighting}
  in vec3 way;
  out vec4 color;
  void main() { color = linearToOutputTexel(vec4(skyAt(normalize(way)), 1.0)); }`;

export const seaVertex = /* glsl */`
  out vec3 at; // east, north, up
  void main() {
    vec4 w = modelMatrix * vec4(position, 1.0);
    at = vec3(w.x, -w.z, w.y);
    gl_Position = projectionMatrix * viewMatrix * w;
  }`;
export const seaFragment = /* glsl */`
  ${heightLookup}
  ${lighting}
  uniform sampler2D picture; // what is above the water, upside down
  uniform bool reflecting;
  uniform bool land;         // the land goes on past the edge, as in a mirror
  uniform vec2 screen;
  uniform float time;
  in vec3 at;
  out vec4 color;
  vec2 ripple(vec2 p, vec2 along, float wave, float speed) { // the slope of one train of waves
    float k = 6.2832 / wave, seen = 1.0 - smoothstep(0.15, 0.45, length(fwidth(p)) / wave); // too fine to draw far away
    return along * cos(dot(p, along) * k + time * speed * k) * seen;
  }
  void main() {
    vec2 p = at.xy;
    bool inside = all(greaterThanEqual(p, vec2(0.0))) && all(lessThanEqual(p, vec2(size)));
    // Past the edge the ground goes on down.
    vec2 edge = clamp(p, vec2(0.0), vec2(size));
    float depth = at.z - heightAt(edge);
    if (!inside) depth = max(depth, 0.5) + 0.4 * distance(p, edge);
    if (!inside && land && all(greaterThan(p, vec2(-size))) && all(lessThan(p, vec2(2.0 * size)))) depth = at.z - heightAt(size - abs(size - abs(p)));
    vec3 v = cameraAt - at;
    float away = length(v);
    v /= away;
    float calm = 1.0 / (1.0 + away * 0.004);
    vec2 q = p + 3.0 * vec2(sin(p.y * 0.043), cos(p.x * 0.037)); // so that crests bend
    vec2 s = ripple(q, vec2(0.80, 0.60), 11.0, 1.9) * 0.030 + ripple(q, vec2(-0.45, 0.89), 6.3, 1.5) * 0.028
      + ripple(q, vec2(0.97, -0.24), 2.9, 1.1) * 0.030 * smoothstep(400.0, 60.0, away) + ripple(q, vec2(-0.71, -0.70), 1.3, 0.8) * 0.032 * smoothstep(120.0, 15.0, away);
    s *= calm;
    vec3 n = normalize(vec3(-s, 1.0));
    if (v.z < 0.0) { color = linearToOutputTexel(vec4(mix(horizon, vec3(0.03, 0.12, 0.16), 0.6), 0.75)); return; } // seen from below
    float mirror = 0.03 + 0.97 * pow(1.0 - max(dot(n, v), 0.0), 5.0);
    vec3 r = reflect(-v, n);
    vec3 up = skyAt(vec3(r.xy, max(r.z, 0.02)));
    if (reflecting) {
      vec4 seen = texture(picture, clamp(gl_FragCoord.xy / screen + s * vec2(0.55, 0.9), 0.001, 0.999));
      up = mix(up, seen.rgb, seen.a);
    }
    float sun = inside ? sunAt(p, at.z, size) : 1.0;
    vec3 day = sunLight * max(sunDir.z, 0.0) * 0.8 * sun + overLight * 1.3;
    vec3 body = mix(vec3(0.055, 0.20, 0.215), vec3(0.012, 0.062, 0.115), 1.0 - exp(-depth / 9.0)) * day * day * 2.4;
    float thick = mix(0.30, 1.0, 1.0 - exp(-max(depth, 0.0) / 4.5));
    vec3 c = mix(body, up, mirror);
    c += sunLight * sunLight * 5.0 * pow(max(dot(r, sunDir), 0.0), 420.0) * sun;
    float alpha = max(thick, mirror);
    if (!inside) c = mix(c, horizon, smoothstep(size * 2.0, size * 14.0, away));
    if (!inside && !land) alpha = 1.0;
    color = linearToOutputTexel(vec4(c, alpha));
  }`;

// Where the map was cut out of the world: earth, down to its lowest place.
export const sideVertex = /* glsl */`
  ${heightLookup}
  uniform float floorAt;
  out vec3 at;
  out vec3 facing;
  void main() {
    float t = position.x * size;
    int side = int(position.z + 0.5);
    vec2 p = side == 0 ? vec2(t, 0.0) : side == 1 ? vec2(size, t) : side == 2 ? vec2(t, size) : vec2(0.0, t);
    facing = side == 0 ? vec3(0, -1, 0) : side == 1 ? vec3(1, 0, 0) : side == 2 ? vec3(0, 1, 0) : vec3(-1, 0, 0);
    float h = heightAt(p);
    at = vec3(p, mix(floorAt, h, position.y));
    gl_Position = projectionMatrix * viewMatrix * vec4(at.x, at.z, -at.y, 1.0);
  }`;
export const sideFragment = /* glsl */`
  ${heightLookup}
  ${lighting}
  uniform bool flipped;
  uniform float water;
  in vec3 at;
  in vec3 facing;
  out vec4 color;
  void main() {
    if (flipped && at.z < water || dot(facing, cameraAt - at) < 0.0) discard;
    float down = heightAt(at.xy) - at.z;
    vec3 c = mix(vec3(0.55, 0.43, 0.31), vec3(0.47, 0.42, 0.38), smoothstep(1.0, 9.0, down));
    c *= 1.0 - 0.10 * step(0.5, fract(at.z / 7.0 + sin((at.x + at.y) / 61.0) * 0.4));
    vec3 light = lightOn(facing, 1.0) * 0.9;
    color = linearToOutputTexel(vec4(c * c * light * light, 1.0));
  }`;

// Trees, houses and the figure.
export const thingVertex = /* glsl */`
  in vec3 paint;
  out vec3 n;
  out vec3 dye;
  out vec3 at;
  out float base;
  void main() {
    vec4 w = modelMatrix * instanceMatrix * vec4(position, 1.0);
    vec3 v = normalize(mat3(instanceMatrix) * normal);
    n = vec3(v.x, -v.z, v.y);
    at = vec3(w.x, -w.z, w.y);
    base = instanceMatrix[3].y;
    dye = paint;
    #ifdef USE_INSTANCING_COLOR
      dye *= instanceColor;
    #endif
    gl_Position = projectionMatrix * viewMatrix * w;
  }`;
export const thingFragment = /* glsl */`
  ${lighting}
  uniform float size;
  uniform bool flipped;
  uniform float water;
  in vec3 n;
  in vec3 dye;
  in vec3 at;
  in float base;
  out vec4 color;
  void main() {
    if (flipped && at.z < water) discard;
    vec3 light = lightOn(normalize(n), sunAt(at.xy, at.z, size));
    light *= mix(0.72, 1.0, smoothstep(0.0, 3.0, at.z - base)); // darker near the ground
    color = linearToOutputTexel(vec4(dye * dye * light * light, 1.0));
  }`;
