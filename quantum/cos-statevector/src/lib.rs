use cos_ir::{Circuit, Gate, QuantumEngine, SampleConfig, SampleResult};
use num_complex::Complex32;
use std::collections::HashMap;

/// Practical dense-statevector ceiling for an 8-12GB ARM device.
/// 28 qubits -> 2^28 amplitudes * 8 bytes (Complex32) ~= 2.1GB.
pub const MAX_LOCAL_QUBITS: usize = 28;

/// Upper bound on requested measurement shots, to keep a hostile or
/// malformed payload from turning a simulation call into a denial-of-
/// service loop.
pub const MAX_SHOTS: usize = 10_000_000;

pub struct StatevectorEngine {
    qubits: usize,
    amplitudes: Vec<Complex32>,
}

impl StatevectorEngine {
    pub fn new(qubits: usize, max_allowed_ram: usize) -> Result<Self, &'static str> {
        if qubits == 0 || qubits > MAX_LOCAL_QUBITS {
            return Err("Invalid qubit allocation");
        }

        let size = 1usize
            .checked_shl(qubits as u32)
            .ok_or("Qubit shift overflow")?;

        let required = size
            .checked_mul(std::mem::size_of::<Complex32>())
            .ok_or("Memory calculation overflow")?;

        if required > max_allowed_ram {
            return Err("Memory policy violation: Allocation exceeds safe limits");
        }

        let mut amplitudes = vec![Complex32::new(0.0, 0.0); size];
        amplitudes[0] = Complex32::new(1.0, 0.0);

        Ok(Self { qubits, amplitudes })
    }

    pub fn get_statevector(&self) -> &[Complex32] {
        &self.amplitudes
    }

    /// Safely injects an amplitude for integration/regression testing.
    /// Feature-gated (not `#[cfg(test)]`) because integration tests in
    /// tests/ compile the crate as an external dependency and cannot see
    /// unit-test-only items; the feature flag is the correct bridge.
    #[cfg(feature = "test-utils")]
    pub fn inject_test_state(
        &mut self,
        index: usize,
        value: Complex32,
    ) -> Result<(), &'static str> {
        if index >= self.amplitudes.len() {
            return Err("Statevector index out of bounds");
        }
        self.amplitudes[index] = value;
        Ok(())
    }

    /// Renormalizes the statevector after gate execution to correct
    /// accumulated floating-point drift. Accumulates in f64 for precision
    /// even though amplitudes are stored as Complex32, and fails closed
    /// (rather than silently continuing) on non-finite or zero norms so a
    /// corrupted state can never propagate into sampling.
    fn normalize(&mut self) -> Result<(), &'static str> {
        let norm = self
            .amplitudes
            .iter()
            .map(|x| x.norm_sqr() as f64)
            .sum::<f64>()
            .sqrt();

        if !norm.is_finite() {
            return Err("Statevector norm is not finite");
        }

        if norm <= f64::EPSILON {
            return Err("Cannot normalize zero statevector");
        }

        let inv_norm = (1.0 / norm) as f32;

        if !inv_norm.is_finite() {
            return Err("Normalization factor overflow");
        }

        for amp in &mut self.amplitudes {
            *amp *= inv_norm;
        }

        Ok(())
    }
}

impl QuantumEngine for StatevectorEngine {
    fn execute(&mut self, circuit: &Circuit) -> Result<(), &'static str> {
        if circuit.qubits != self.qubits {
            return Err("Circuit size does not match simulator configuration");
        }

        circuit.validate()?;

        for gate in &circuit.gates {
            match *gate {
                Gate::H { target } => {
                    let step = 1 << target;
                    for i in (0..self.amplitudes.len()).step_by(2 * step) {
                        for j in 0..step {
                            let u = self.amplitudes[i + j];
                            let t = self.amplitudes[i + j + step];
                            let inv_sqrt2 = 1.0f32 / 2.0f32.sqrt();
                            self.amplitudes[i + j] = (u + t) * inv_sqrt2;
                            self.amplitudes[i + j + step] = (u - t) * inv_sqrt2;
                        }
                    }
                }
                Gate::CX { control, target } => {
                    let c_mask = 1 << control;
                    let t_mask = 1 << target;
                    for i in 0..self.amplitudes.len() {
                        if (i & c_mask) != 0 && (i & t_mask) == 0 {
                            let counterpart = i | t_mask;
                            self.amplitudes.swap(i, counterpart);
                        }
                    }
                }
            }
        }

        // Prevent accumulated floating-point drift from corrupting the
        // probability distribution downstream.
        self.normalize()?;
        Ok(())
    }

    fn sample(&mut self, config: SampleConfig) -> Result<SampleResult, &'static str> {
        if config.shots == 0 || config.shots > MAX_SHOTS {
            return Err("Shot count outside allowed range");
        }

        // The library enforces its own normalization boundary rather than
        // trusting the caller (CLI, FFI, or any future embedder) to have
        // validated it upstream.
        let probability_sum: f64 = self.amplitudes.iter().map(|x| x.norm_sqr() as f64).sum();

        if (probability_sum - 1.0).abs() > 1e-6 {
            return Err("Statevector probability normalization failure");
        }

        let mut counts = HashMap::new();
        let mut rng = config.seed;

        for _ in 0..config.shots {
            rng = rng
                .wrapping_mul(6364136223846793005)
                .wrapping_add(1442695040888963407);
            let val = (rng as f64) / (u64::MAX as f64);
            let mut acc = 0.0f64;
            let mut sampled_idx = 0;

            for (idx, amp) in self.amplitudes.iter().enumerate() {
                acc += amp.norm_sqr() as f64;
                if val <= acc {
                    sampled_idx = idx;
                    break;
                }
            }
            let key = format!("{:0width$b}", sampled_idx, width = self.qubits);
            *counts.entry(key).or_insert(0) += 1;
        }

        Ok(SampleResult { counts })
    }
}
