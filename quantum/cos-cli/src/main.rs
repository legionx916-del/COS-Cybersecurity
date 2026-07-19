use cos_ir::{Circuit, DeviceCompact, QuantumEngine, QuantumIR, SampleConfig, TelemetryEnvelope};
use cos_ir::{COS_VERSION, POLICY_VERSION};
use cos_estimator::DataProtectionWindow;
use cos_inventory::AssetInventory;
use cos_policy::scoring::calculate_exposure_risk;
use cos_runtime::detect_hardware_profile;
use cos_statevector::StatevectorEngine;

use std::env;
use std::fs::File;
use std::io::Read;

const SYSTEM_DEFAULT_MEM_BUDGET: usize = 512 * 1024 * 1024; // 512MB RAM budget limit
const MAX_CLI_QUBITS: usize = 28; // Mirrors cos_statevector::MAX_LOCAL_QUBITS

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let args: Vec<String> = env::args().collect();

    if args.contains(&"--version".to_string()) || args.contains(&"-v".to_string()) {
        println!("COS-QVM {}", COS_VERSION);
        println!("Policy: {}", POLICY_VERSION);
        return Ok(());
    }

    if args.len() < 3 {
        eprintln!("Usage:");
        eprintln!("  cos-qvm security <scan | score> <asset.json>");
        eprintln!("  cos-qvm inventory scan <inventory.json>");
        eprintln!("  cos-qvm estimator window --start Y --years N --threat-year Y");
        eprintln!("  cos-qvm quantum <bell | simulation> <payload.json> [--shots N] [--seed S]");
        eprintln!("  cos-qvm hardware profile");
        eprintln!("  cos-qvm --version");
        std::process::exit(1);
    }

    let subsystem = args[1].as_str();
    let action = args[2].as_str();

    match subsystem {
        "security" => {
            if args.len() < 4 {
                eprintln!("Error: Target JSON file path required.");
                std::process::exit(1);
            }
            let mut file = File::open(&args[3])?;
            let mut content = String::new();
            file.read_to_string(&mut content)?;

            let payload: QuantumIR = serde_json::from_str(&content)?;
            let context = payload
                .security_context
                .ok_or("No security context found in payload")?;

            let result_report = calculate_exposure_risk(&context);
            let profile = detect_hardware_profile();

            match action {
                "scan" | "score" => {
                    let envelope = TelemetryEnvelope {
                        cos_version: COS_VERSION.to_string(),
                        module: "security-intelligence".to_string(),
                        timestamp: "local".to_string(),
                        device: DeviceCompact {
                            architecture: profile.architecture,
                        },
                        result: result_report,
                    };
                    println!("{}", serde_json::to_string_pretty(&envelope)?);
                }
                _ => {
                    eprintln!("Unknown security sub-action: {}", action);
                    std::process::exit(1);
                }
            }
        }
        "quantum" => {
            let mut shots = 1000;
            let mut seed = 42u64;

            if let Some(pos) = args.iter().position(|r| r == "--shots") {
                if let Some(val) = args.get(pos + 1) {
                    shots = val
                        .parse::<usize>()
                        .ok()
                        .filter(|v| *v > 0 && *v <= 10_000_000)
                        .unwrap_or(1000);
                }
            }

            if let Some(pos) = args.iter().position(|r| r == "--seed") {
                if let Some(val) = args.get(pos + 1) {
                    seed = val.parse::<u64>().unwrap_or(42);
                }
            }

            let mut c = Circuit::new(2);
            if action == "bell" {
                let mut qubits = 2;
                if let Some(pos) = args.iter().position(|r| r == "--qubits") {
                    if let Some(val) = args.get(pos + 1) {
                        qubits = val.parse::<usize>().unwrap_or(2);
                    }
                }
                if qubits < 2 || qubits > MAX_CLI_QUBITS {
                    eprintln!(
                        "Error: Qubit range must be between 2 and {}.",
                        MAX_CLI_QUBITS
                    );
                    std::process::exit(1);
                }
                c = Circuit::new(qubits);
                c.h(0);
                c.cx(0, 1);
            } else if action == "simulation" {
                if args.len() < 4 {
                    eprintln!("Error: Payload path required for simulation execution");
                    std::process::exit(1);
                }
                let mut file = File::open(&args[3])?;
                let mut content = String::new();
                file.read_to_string(&mut content)?;
                let payload: QuantumIR = serde_json::from_str(&content)?;
                let parsed_circuit = payload
                    .circuit
                    .ok_or("No simulation circuit located in QuantumIR payload")?;

                if parsed_circuit.qubits < 1 || parsed_circuit.qubits > MAX_CLI_QUBITS {
                    eprintln!(
                        "Error: Target simulation qubits out of local boundaries (1-{}).",
                        MAX_CLI_QUBITS
                    );
                    std::process::exit(1);
                }
                c = parsed_circuit;
            } else {
                eprintln!("Unknown quantum sub-action: {}", action);
                std::process::exit(1);
            }

            // Validate at the IR boundary before allocating simulator state.
            c.validate()?;

            let mut engine = StatevectorEngine::new(c.qubits, SYSTEM_DEFAULT_MEM_BUDGET)?;
            engine.execute(&c)?;
            let samples = engine.sample(SampleConfig { shots, seed })?;

            let envelope = TelemetryEnvelope {
                cos_version: COS_VERSION.to_string(),
                module: "simulation-engine".to_string(),
                timestamp: "local".to_string(),
                device: DeviceCompact {
                    architecture: std::env::consts::ARCH.to_string(),
                },
                result: samples,
            };
            println!("{}", serde_json::to_string_pretty(&envelope)?);
        }
        "hardware" => {
            if action == "profile" {
                let profile = detect_hardware_profile();
                let envelope = TelemetryEnvelope {
                    cos_version: COS_VERSION.to_string(),
                    module: "device-profiler".to_string(),
                    timestamp: "local".to_string(),
                    device: DeviceCompact {
                        architecture: profile.architecture.clone(),
                    },
                    result: profile,
                };
                println!("{}", serde_json::to_string_pretty(&envelope)?);
            } else {
                eprintln!("Unknown hardware sub-action: {}", action);
                std::process::exit(1);
            }
        }
        "inventory" => {
            if action != "scan" {
                eprintln!("Unknown inventory sub-action: {}", action);
                std::process::exit(1);
            }
            if args.len() < 4 {
                eprintln!("Error: Target inventory JSON file path required.");
                std::process::exit(1);
            }
            let mut file = File::open(&args[3])?;
            let mut content = String::new();
            file.read_to_string(&mut content)?;

            let inventory: AssetInventory = serde_json::from_str(&content)?;
            let report = inventory.generate_report();
            let profile = detect_hardware_profile();

            let envelope = TelemetryEnvelope {
                cos_version: COS_VERSION.to_string(),
                module: "asset-inventory".to_string(),
                timestamp: "local".to_string(),
                device: DeviceCompact {
                    architecture: profile.architecture,
                },
                result: report,
            };
            println!("{}", serde_json::to_string_pretty(&envelope)?);
        }
        "estimator" => {
            if action != "window" {
                eprintln!("Unknown estimator sub-action: {}", action);
                std::process::exit(1);
            }

            let mut start = None;
            let mut years = None;
            let mut threat_year = None;

            if let Some(pos) = args.iter().position(|r| r == "--start") {
                start = args.get(pos + 1).and_then(|v| v.parse::<u64>().ok());
            }
            if let Some(pos) = args.iter().position(|r| r == "--years") {
                years = args.get(pos + 1).and_then(|v| v.parse::<u64>().ok());
            }
            if let Some(pos) = args.iter().position(|r| r == "--threat-year") {
                threat_year = args.get(pos + 1).and_then(|v| v.parse::<u64>().ok());
            }

            let (start, years, threat_year) = match (start, years, threat_year) {
                (Some(s), Some(y), Some(t)) => (s, y, t),
                _ => {
                    eprintln!(
                        "Error: estimator window requires --start Y --years N --threat-year Y"
                    );
                    std::process::exit(1);
                }
            };

            let window = DataProtectionWindow::calculate(start, years, threat_year);
            let profile = detect_hardware_profile();

            let envelope = TelemetryEnvelope {
                cos_version: COS_VERSION.to_string(),
                module: "data-protection-window".to_string(),
                timestamp: "local".to_string(),
                device: DeviceCompact {
                    architecture: profile.architecture,
                },
                result: window,
            };
            println!("{}", serde_json::to_string_pretty(&envelope)?);
        }
        _ => {
            eprintln!("Unknown subsystem: {}", subsystem);
            std::process::exit(1);
        }
    }

    Ok(())
}
