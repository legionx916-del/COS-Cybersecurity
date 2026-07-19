use crate::Circuit;
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct QuantumIR {
    pub schema_version: String,
    pub circuit: Option<Circuit>,
    pub security_context: Option<SecurityContext>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SecurityContext {
    pub asset_id: String,
    pub host: String,
    pub crypto_algorithms: Vec<String>,
    pub metadata: AssetMetadata,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AssetMetadata {
    pub classification: String, // e.g., "restricted", "unclassified"
    pub key_age_years: u64,
    pub required_retention_years: u64,
    pub internet_exposed: bool,
}
