use cos_ir::schema::SecurityContext;
use cos_ir::POLICY_VERSION;
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RiskReport {
    pub policy_version: String,
    pub risk_score: u8, // 0-100
    pub priority_rating: String,
    pub vulnerable_keys_detected: Vec<String>,
    pub migration_required: bool,
}

/// Implements a "Harvest Now, Decrypt Later" exposure model: an asset
/// encrypted today with a quantum-vulnerable algorithm and a long
/// required-retention window is at risk of being intercepted now and
/// decrypted later once a cryptanalytically relevant quantum computer
/// exists, even if no such computer exists yet.
pub fn calculate_exposure_risk(context: &SecurityContext) -> RiskReport {
    let mut max_algo_vulnerability = 0u8;
    let mut vulnerable_keys = Vec::new();

    for algo in &context.crypto_algorithms {
        let algo_score = match algo.to_uppercase().as_str() {
            "RSA-2048" | "ECDSA-P256" | "ED25519" => {
                vulnerable_keys.push(algo.clone());
                9 // Shor's algorithm breaks this completely
            }
            "RSA-4096" => {
                vulnerable_keys.push(algo.clone());
                7 // Highly vulnerable, marginally harder to scale to
            }
            "AES-128" | "CHACHA20" => {
                vulnerable_keys.push(algo.clone());
                4 // Grover's algorithm halves effective key strength
            }
            _ => 0, // AES-256 or a native post-quantum algorithm
        };
        if algo_score > max_algo_vulnerability {
            max_algo_vulnerability = algo_score;
        }
    }

    if vulnerable_keys.is_empty() {
        return RiskReport {
            policy_version: POLICY_VERSION.to_string(),
            risk_score: 0,
            priority_rating: "Compliant".to_string(),
            vulnerable_keys_detected: vec![],
            migration_required: false,
        };
    }

    // Base score from raw cryptanalytic weakness (0-45)
    let base_score = max_algo_vulnerability * 5;

    // Data-lifetime threat multiplier (0-30): longer retention windows
    // are more exposed to intercept-and-store-later attacks.
    let lifetime_score = if context.metadata.required_retention_years >= 20 {
        30
    } else if context.metadata.required_retention_years >= 10 {
        20
    } else {
        10
    };

    // Asset criticality and network exposure (0-25)
    let mut asset_exposure = 0;
    if context.metadata.internet_exposed {
        asset_exposure += 15;
    }
    if context.metadata.classification.to_lowercase() == "restricted" {
        asset_exposure += 10;
    }

    // Key-age factor: keys that have already been in service a long time
    // have had a longer window in which to be harvested.
    let key_age_factor = if context.metadata.key_age_years > 10 { 10 } else { 0 };

    let final_score = (base_score + lifetime_score + asset_exposure + key_age_factor).min(100);

    let rating = match final_score {
        80..=100 => "CRITICAL - Immediate transition required",
        50..=79 => "HIGH - Stage transition priority",
        25..=49 => "MEDIUM - Regular lifecycle update",
        _ => "LOW - Monitoring state",
    };

    RiskReport {
        policy_version: POLICY_VERSION.to_string(),
        risk_score: final_score,
        priority_rating: rating.to_string(),
        vulnerable_keys_detected: vulnerable_keys,
        migration_required: final_score > 30,
    }
}
