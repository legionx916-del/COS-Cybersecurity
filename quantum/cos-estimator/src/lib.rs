use serde::{Deserialize, Serialize};

/// Visualizes when data encrypted today is expected to become vulnerable
/// to a future Cryptanalytically Relevant Quantum Computer (CRQC). This is
/// the "Harvest Now, Decrypt Later" timeline companion to cos-policy's
/// point-in-time exposure score: cos-policy answers "how bad is this
/// asset right now", this answers "in what year does that stop being a
/// theoretical risk."
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DataProtectionWindow {
    pub encryption_start_year: u64,
    pub required_confidentiality_years: u64,
    pub estimated_quantum_threat_year: u64,
    pub window_breached: bool,
    pub years_exposed_to_retroactive_decrypt: u64,
}

impl DataProtectionWindow {
    /// `start`: year the data was/will be encrypted.
    /// `protection_years`: how long it must stay confidential.
    /// `threat_year`: estimated year a CRQC capable of breaking the
    /// asset's algorithm exists.
    ///
    /// The window is "breached" if the required confidentiality period
    /// extends past the estimated threat year -- meaning data encrypted
    /// today could still be theoretically sensitive when a quantum
    /// computer capable of decrypting it becomes available, i.e. an
    /// adversary harvesting the ciphertext now could still profitably
    /// decrypt it later.
    pub fn calculate(start: u64, protection_years: u64, threat_year: u64) -> Self {
        let confidentiality_end_year = start + protection_years;
        let window_breached = confidentiality_end_year > threat_year;

        let years_exposed_to_retroactive_decrypt = if window_breached && start < threat_year {
            confidentiality_end_year.saturating_sub(threat_year)
        } else {
            0
        };

        Self {
            encryption_start_year: start,
            required_confidentiality_years: protection_years,
            estimated_quantum_threat_year: threat_year,
            window_breached,
            years_exposed_to_retroactive_decrypt,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn window_breached_when_confidentiality_outlives_threat_year() {
        let w = DataProtectionWindow::calculate(2026, 30, 2040);
        assert!(w.window_breached);
        assert_eq!(w.years_exposed_to_retroactive_decrypt, 16);
    }

    #[test]
    fn window_safe_when_confidentiality_expires_before_threat_year() {
        let w = DataProtectionWindow::calculate(2026, 5, 2040);
        assert!(!w.window_breached);
        assert_eq!(w.years_exposed_to_retroactive_decrypt, 0);
    }
}
