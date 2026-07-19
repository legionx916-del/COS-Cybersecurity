use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub enum QuantumRiskLevel {
    Critical, // Susceptible to total compromise via Shor's algorithm (e.g. standard RSA, ECC)
    Medium,   // Symmetric key degradation via Grover's algorithm (e.g. AES-128)
    Low,      // Post-quantum hardened algorithms or sufficiently long keys (e.g. AES-256, ML-KEM)
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RiskAssessment {
    pub algorithm_family: String,
    pub risk_level: QuantumRiskLevel,
    pub primary_threat_model: String,
    pub target_migration: String,
    pub vulnerability_score: u8,
}

pub fn evaluate_algorithm(algo: &str) -> RiskAssessment {
    match algo.to_uppercase().as_str() {
        "RSA-2048" | "RSA-3072" | "RSA-4096" => RiskAssessment {
            algorithm_family: algo.to_string(),
            risk_level: QuantumRiskLevel::Critical,
            primary_threat_model:
                "Shor's Integer Factorization (complete compromise of TLS/SSH keys)".to_string(),
            target_migration: "ML-KEM-1024 / State-Based Hash Signatures (LMS)".to_string(),
            vulnerability_score: 9,
        },
        "ECDSA-P256" | "ECDSA-P384" | "ED25519" => RiskAssessment {
            algorithm_family: algo.to_string(),
            risk_level: QuantumRiskLevel::Critical,
            primary_threat_model:
                "Shor's Discrete Logarithm (elliptic curve key extraction)".to_string(),
            target_migration: "ML-DSA-65".to_string(),
            vulnerability_score: 9,
        },
        "AES-128" | "CHACHA20" => RiskAssessment {
            algorithm_family: algo.to_string(),
            risk_level: QuantumRiskLevel::Medium,
            primary_threat_model:
                "Grover's Unstructured Search (effective security strength reduced to 64-bit)"
                    .to_string(),
            target_migration: "AES-256 (symmetric key size doubling)".to_string(),
            vulnerability_score: 4,
        },
        "AES-256" => RiskAssessment {
            algorithm_family: algo.to_string(),
            risk_level: QuantumRiskLevel::Low,
            primary_threat_model:
                "Grover's Unstructured Search (effective strength remains 128-bit; safe limit)"
                    .to_string(),
            target_migration: "None required".to_string(),
            vulnerability_score: 1,
        },
        _ => RiskAssessment {
            algorithm_family: algo.to_string(),
            risk_level: QuantumRiskLevel::Low,
            primary_threat_model: "Unknown or custom security profiling required".to_string(),
            target_migration: "Audit for post-quantum crypto-agility".to_string(),
            vulnerability_score: 0,
        },
    }
}
