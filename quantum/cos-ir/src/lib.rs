pub mod schema;
pub mod telemetry;

use serde::{Deserialize, Serialize};
use std::collections::HashMap;

pub use schema::*;
pub use telemetry::*;

// Centralized system version metadata. COS_VERSION is injected at compile
// time from the workspace-root VERSION file (see build.rs); it is the
// single source of truth every subsystem reads from instead of hardcoding
// a literal in multiple places.
pub const COS_VERSION: &str = env!("COS_VERSION");
pub const POLICY_VERSION: &str = "COS-PQC-0.2";

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Circuit {
    pub qubits: usize,
    pub gates: Vec<Gate>,
}

impl Circuit {
    pub fn new(qubits: usize) -> Self {
        Self {
            qubits,
            gates: Vec::new(),
        }
    }

    pub fn h(&mut self, target: usize) {
        self.gates.push(Gate::H { target });
    }

    pub fn cx(&mut self, control: usize, target: usize) {
        self.gates.push(Gate::CX { control, target });
    }

    /// Validates gate targets against the declared qubit count at the IR
    /// contract boundary, before any engine allocates or executes state.
    /// This intercepts malformed JSON payloads (e.g. a CX targeting an
    /// index that doesn't exist) at deserialization time rather than
    /// inside the simulator.
    pub fn validate(&self) -> Result<(), &'static str> {
        for gate in &self.gates {
            match gate {
                Gate::H { target } => {
                    if *target >= self.qubits {
                        return Err("Invalid H target: target index out of bounds");
                    }
                }
                Gate::CX { control, target } => {
                    if *control >= self.qubits || *target >= self.qubits {
                        return Err("Invalid CX target: index out of bounds");
                    }
                    if control == target {
                        return Err("CX control equals target");
                    }
                }
            }
        }
        Ok(())
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub enum Gate {
    H { target: usize },
    CX { control: usize, target: usize },
}

pub trait QuantumEngine {
    fn execute(&mut self, circuit: &Circuit) -> Result<(), &'static str>;
    fn sample(&mut self, config: SampleConfig) -> Result<SampleResult, &'static str>;
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SampleConfig {
    pub shots: usize,
    pub seed: u64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SampleResult {
    pub counts: HashMap<String, usize>,
}
