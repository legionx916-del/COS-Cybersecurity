use cos_ir::schema::{AssetMetadata, SecurityContext};
use cos_policy::scoring::calculate_exposure_risk;

#[test]
fn test_harvest_now_decrypt_later_detection() {
    let ctx = SecurityContext {
        asset_id: "bank-core-ledger".into(),
        host: "internal-sub-network".into(),
        crypto_algorithms: vec!["RSA-2048".into()],
        metadata: AssetMetadata {
            classification: "restricted".into(),
            key_age_years: 15,
            required_retention_years: 30,
            internet_exposed: true,
        },
    };

    let report = calculate_exposure_risk(&ctx);

    assert_eq!(report.policy_version, "COS-PQC-0.2");
    assert!(report.risk_score >= 80);
    assert!(report.migration_required);
    assert_eq!(report.priority_rating, "CRITICAL - Immediate transition required");
}

#[test]
fn test_compliant_asset_no_vulnerable_algorithms() {
    let ctx = SecurityContext {
        asset_id: "internal-cache".into(),
        host: "isolated-segment".into(),
        crypto_algorithms: vec!["AES-256".into()],
        metadata: AssetMetadata {
            classification: "unclassified".into(),
            key_age_years: 1,
            required_retention_years: 2,
            internet_exposed: false,
        },
    };

    let report = calculate_exposure_risk(&ctx);

    assert_eq!(report.risk_score, 0);
    assert_eq!(report.priority_rating, "Compliant");
    assert!(!report.migration_required);
    assert!(report.vulnerable_keys_detected.is_empty());
}

#[test]
fn test_low_retention_short_lived_key_scores_lower() {
    let ctx = SecurityContext {
        asset_id: "session-cache".into(),
        host: "internal-only".into(),
        crypto_algorithms: vec!["AES-128".into()],
        metadata: AssetMetadata {
            classification: "unclassified".into(),
            key_age_years: 1,
            required_retention_years: 1,
            internet_exposed: false,
        },
    };

    let report = calculate_exposure_risk(&ctx);

    assert!(report.risk_score < 50);
    assert!(!report.vulnerable_keys_detected.is_empty());
}
