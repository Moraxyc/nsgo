const third = 1.0 / 3.0;
const seed = 2654435769u;
@group(0) @binding(0) var<storage, read_write> data: array<f32>;

fn hash(x: u32) -> u32 {
	var h = x ^ seed;
	for (var i = 65u; i > 1u; i -= 2u) { h = (h * 16777619u) ^ i; }
	return h;
}

@compute @workgroup_size(8, 2)
fn run(@builtin(global_invocation_id) id: vec3u) {
	var n = -2147483648;
	for (var i = 0; i < 64; i++) { n += i * 3; }
	var on = true;
	loop {
		if (!on) { break; }
		on = false;
	}
	let table = array<f32, 4>(third, 0.5, -1.0, 1e-38);
	data[id.x] = table[id.y & 3u] * f32(hash(id.x)) + f32(n) + 3.141592653589793 + f32(vec3i(1, -2, 4294967295 - 4294967290).z);
}
