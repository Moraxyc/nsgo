package canvasdither

// shaderBody dithers c as the pattern does at pixel p, in the words HLSL and
// MSL share, which GLSL's are close to.
const shaderBody = `float4 nsgoOut(float4 c, float4 p) {
	uint2 q = uint2(p.xy);
	uint v = q.x ^ q.y, y = q.y;
	uint rank = ((v & 1u) << 5u) | ((y & 1u) << 4u) | ((v & 2u) << 2u) | ((y & 2u) << 1u) | ((v & 4u) >> 1u) | ((y & 4u) >> 2u);
	return floor(c * 255.0 + (float(rank) + 0.5) / 64.0) / 255.0;
}
`

const glslBody = `vec4 nsgoOut(vec4 c, vec4 p) {
	uvec2 q = uvec2(p.xy);
	uint v = q.x ^ q.y, y = q.y;
	uint rank = ((v & 1u) << 5u) | ((y & 1u) << 4u) | ((v & 2u) << 2u) | ((y & 2u) << 1u) | ((v & 4u) >> 1u) | ((y & 4u) >> 2u);
	return floor(c * 255.0 + (float(rank) + 0.5) / 64.0) / 255.0;
}
`

const mslBody = "static " + shaderBody

// plain leaves the color as it is.
const plain = "#define nsgoOut(c, p) (c)\n"

// GLSL, HLSL and MSL return the declaration of nsgoOut(c, p), which a canvas
// pass's fragment stage gives its color c and the fragment's position p. With
// on, it dithers the color for a target of 8 bits a channel; else it gives c.
func GLSL(on bool) string {
	if !on {
		return plain
	}
	return glslBody
}

func HLSL(on bool) string {
	if !on {
		return plain
	}
	return shaderBody
}

func MSL(on bool) string {
	if !on {
		return plain
	}
	return mslBody
}
