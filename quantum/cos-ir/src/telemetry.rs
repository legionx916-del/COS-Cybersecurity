use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DeviceCompact {
    pub architecture: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TelemetryEnvelope<T> {
    pub cos_version: String,
    pub module: String,
    pub timestamp: String,
    pub device: DeviceCompact,
    pub result: T,
}
