use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DeviceProfile {
    pub architecture: String,
    pub cpu_cores: usize,
    pub available_memory_bytes: u64,
    pub neon_support: bool,
    pub recommended_statevector_limit: u8,
}

/// Inspects the running device to let the router automatically adapt
/// execution parameters (max qubit count, thread count) to what the
/// hardware can actually support, rather than assuming desktop-class
/// resources on an ARM/Android/Termux target.
pub fn detect_hardware_profile() -> DeviceProfile {
    let cpu_cores = num_cpus::get();

    let mut neon_support = false;
    let arch = std::env::consts::ARCH;

    #[cfg(target_arch = "aarch64")]
    {
        if std::arch::is_aarch64_feature_detected!("neon") {
            neon_support = true;
        }
    }

    // Rough parsing of system memory for Unix/Android environments.
    let available_memory_bytes = if let Ok(mem_info) = std::fs::read_to_string("/proc/meminfo") {
        mem_info
            .lines()
            .find(|line| line.starts_with("MemTotal:"))
            .and_then(|line| {
                line.split_whitespace()
                    .nth(1)
                    .and_then(|kb| kb.parse::<u64>().ok())
                    .map(|kb| kb * 1024)
            })
            .unwrap_or(4 * 1024 * 1024 * 1024) // Fallback to 4GB if parsing fails
    } else {
        4 * 1024 * 1024 * 1024
    };

    // Each additional qubit doubles statevector memory requirements, so
    // this caps the recommended local simulation size to what fits
    // safely within available RAM.
    let recommended_statevector_limit = match available_memory_bytes {
        m if m >= 8 * 1024 * 1024 * 1024 => 28,
        m if m >= 4 * 1024 * 1024 * 1024 => 26,
        m if m >= 2 * 1024 * 1024 * 1024 => 24,
        _ => 20,
    };

    DeviceProfile {
        architecture: arch.to_string(),
        cpu_cores,
        available_memory_bytes,
        neon_support,
        recommended_statevector_limit,
    }
}
