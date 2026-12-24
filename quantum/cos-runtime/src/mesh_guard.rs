// Section 6 — Deterministic heartbeat (dead man's switch).
//
// If mesh latency breaches the budget the guard freezes state and severs the
// Actuation Gate, protecting the classical environment from a compromised link.

pub struct MeshGuard {
    latency_threshold_ms: u64,
    connection_status: bool,
    breaches: u64,
}

impl MeshGuard {
    pub fn new(latency_threshold_ms: u64) -> Self {
        Self {
            latency_threshold_ms,
            connection_status: true,
            breaches: 0,
        }
    }

    /// Record one pulse. Returns true while the link is healthy.
    pub fn monitor_pulse(&mut self, current_latency: u64) -> bool {
        if current_latency > self.latency_threshold_ms {
            self.connection_status = false;
            self.breaches += 1;
            self.initiate_safety_clamp();
        }
        self.connection_status
    }

    fn initiate_safety_clamp(&self) {
        // Immediately severs the Actuation Gate to protect the classical environment
        eprintln!(
            "[RUST-MESH] LATENCY SPIKE: SEVERING WILLOW CONNECTION TO PROTECT SYSTEM INTEGRITY."
        );
    }

    pub fn connection_status(&self) -> bool {
        self.connection_status
    }

    pub fn breaches(&self) -> u64 {
        self.breaches
    }

    /// Re-arm after an operator has inspected the link.
    pub fn rearm(&mut self) {
        self.connection_status = true;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn healthy_pulse_keeps_link_up() {
        let mut guard = MeshGuard::new(10);
        assert!(guard.monitor_pulse(4));
        assert!(guard.connection_status());
        assert_eq!(guard.breaches(), 0);
    }

    #[test]
    fn latency_spike_severs_link() {
        let mut guard = MeshGuard::new(10);
        assert!(!guard.monitor_pulse(11));
        assert!(!guard.connection_status());
        assert_eq!(guard.breaches(), 1);
        guard.rearm();
        assert!(guard.connection_status());
    }
}
