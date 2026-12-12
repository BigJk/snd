/**
 * Encoding for values that are passed as route parameters, for example the entry and config JSON of
 * `/extern-print/template/:id/:json/:config` (see rpc/route_param.go for the backend side).
 *
 * `atob` and `btoa` work on binary strings with one Latin-1 character per byte, so they can't be used
 * for text: `atob` turns the UTF-8 bytes of "5–6" into "5â€“6", and `btoa` throws on characters above
 * U+00FF. Values are therefore encoded as UTF-8 first. The result is unpadded base64url, because the
 * "/" of standard base64 would split the route parameter.
 */

/** Encodes text as unpadded base64url of its UTF-8 bytes. */
export function encodeRouteParam(text: string): string {
	let binary = '';
	for (const byte of new TextEncoder().encode(text)) {
		binary += String.fromCharCode(byte);
	}
	return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

/**
 * Decodes a route parameter created by encodeRouteParam. Standard base64 with or without padding is
 * accepted too, so links and backend URLs of older versions keep working.
 */
export function decodeRouteParam(value: string): string {
	let base64 = value.replace(/-/g, '+').replace(/_/g, '/');
	while (base64.length % 4 !== 0) {
		base64 += '=';
	}
	const binary = atob(base64);
	return new TextDecoder().decode(Uint8Array.from(binary, (c) => c.charCodeAt(0)));
}

/** Decodes a route parameter that contains JSON. */
export function decodeRouteParamJSON<T = any>(value: string): T {
	return JSON.parse(decodeRouteParam(value));
}
