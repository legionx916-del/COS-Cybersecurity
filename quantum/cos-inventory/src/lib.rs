pub mod rules;

use rules::{evaluate_algorithm, QuantumRiskLevel, RiskAssessment};
use serde::{Deserialize, Serialize};

#[derive(Debug, Serialize, Deserialize)]
pub struct AssetInventory {
    pub asset_id: String,
    pub host: String,
    pub detected_algorithms: Vec<String>,
}

#[derive(Debug, Serialize, Deserialize)]
pub struct AssetAssessmentReport {
    pub asset_id: String,
    pub host: String,
    pub global_quantum_risk: String,
    pub maximum_vulnerability_score: u8,
    pub vulnerabilities: Vec<RiskAssessment>,
    pub migration_directives: Vec<String>,
}

impl AssetInventory {
    pub fn generate_report(&self) -> AssetAssessmentReport {
        let mut vulnerabilities = Vec::new();
        let mut max_score = 0;
        let mut global_risk = QuantumRiskLevel::Low;

        for algo in &self.detected_algorithms {
            let assessment = evaluate_algorithm(algo);
            if assessment.vulnerability_score > max_score {
                max_score = assessment.vulnerability_score;
            }
            match assessment.risk_level {
                QuantumRiskLevel::Critical => global_risk = QuantumRiskLevel::Critical,
                QuantumRiskLevel::Medium => {
                    if let QuantumRiskLevel::Low = global_risk {
                        global_risk = QuantumRiskLevel::Medium;
                    }
                }
                QuantumRiskLevel::Low => {}
            }
            vulnerabilities.push(assessment);
        }

        let global_risk_str = match global_risk {
            QuantumRiskLevel::Critical => "CRITICAL (immediate PQC planning required)",
            QuantumRiskLevel::Medium => "MEDIUM (update configurations during next maintenance cycle)",
            QuantumRiskLevel::Low => "LOW (compliant with known post-quantum baselines)",
        };

        let migration_directives: Vec<String> = vulnerabilities
            .iter()
            .filter(|v| v.vulnerability_score > 1)
            .map(|v| {
                format!(
                    "For {}: Transition to {}",
                    v.algorithm_family, v.target_migration
                )
            })
            .collect();

        AssetAssessmentReport {
            asset_id: self.asset_id.clone(),
            host: self.host.clone(),
            global_quantum_risk: global_risk_str.to_string(),
            maximum_vulnerability_score: max_score,
            vulnerabilities,
            migration_directives,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn critical_algorithm_drives_global_risk_to_critical() {
        let inv = AssetInventory {
            asset_id: "vpn-gateway-01".into(),
            host: "10.0.0.5".into(),
            detected_algorithms: vec!["AES-256".into(), "RSA-2048".into()],
        };
        let report = inv.generate_report();
        assert_eq!(report.global_quantum_risk, "CRITICAL (immediate PQC planning required)");
        assert_eq!(report.maximum_vulnerability_score, 9);
        assert_eq!(report.migration_directives.len(), 1);
    }

    #[test]
    fn fully_compliant_asset_produces_no_migration_directives() {
        let inv = AssetInventory {
            asset_id: "backup-store".into(),
            host: "10.0.0.9".into(),
            detected_algorithms: vec!["AES-256".into()],
        };
        let report = inv.generate_report();
        assert_eq!(report.global_quantum_risk, "LOW (compliant with known post-quantum baselines)");
        assert!(report.migration_directives.is_empty());
    }
}
