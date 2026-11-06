export function applyEnvironmentHeaders(_url, _method, headers = {}) {
  return headers
}

export function publishEnvironmentResponse() {}

// Community has local cache provenance only. Do not interpret remote headers.
export function readEnvironmentResponseMetadata() { return null }
