use cos_ir::{Circuit, QuantumEngine, SampleConfig};
use cos_statevector::StatevectorEngine;

#[test]
fn test_bell_state_deterministic_amplitudes() {
    let mut engine = StatevectorEngine::new(2, 1024).unwrap();
    let mut circuit = Circuit::new(2);
    circuit.h(0);
    circuit.cx(0, 1);

    engine.execute(&circuit).unwrap();
    let statevector = engine.get_statevector();

    // Expected amplitude for |00> and |11> is 1 / sqrt(2) ~= 0.7071
    let expected = 1.0 / 2.0_f64.sqrt();
    let epsilon = 1e-5;

    let p_00 = statevector[0].norm() as f64;
    let p_11 = statevector[3].norm() as f64;

    assert!((p_00 - expected).abs() < epsilon);
    assert!((p_11 - expected).abs() < epsilon);

    // Cross-states |01> and |10> must be mathematically zero
    assert!((statevector[1].norm() as f64) < epsilon);
    assert!((statevector[2].norm() as f64) < epsilon);
}

#[test]
fn test_bell_state_statistical_tolerances() {
    let mut engine = StatevectorEngine::new(2, 1024 * 1024).unwrap();
    let mut circuit = Circuit::new(2);
    circuit.h(0);
    circuit.cx(0, 1);

    engine.execute(&circuit).unwrap();
    let result = engine
        .sample(SampleConfig {
            shots: 1000,
            seed: 1337,
        })
        .unwrap();

    let count_00 = result.counts.get("00").copied().unwrap_or(0);
    let count_11 = result.counts.get("11").copied().unwrap_or(0);

    // Loose bounds to avoid transient CI flakiness
    assert!(count_00 > 350 && count_00 < 650);
    assert!(count_11 > 350 && count_11 < 650);
    assert!(!result.counts.contains_key("01"));
    assert!(!result.counts.contains_key("10"));
}

#[test]
fn test_gate_bounds_protection() {
    let mut engine = StatevectorEngine::new(3, 1024 * 1024).unwrap();
    let mut invalid_circuit = Circuit::new(3);
    invalid_circuit.h(50); // Out of bounds

    // Intercepted at the IR contract level before it ever reaches the engine
    let validation_result = invalid_circuit.validate();
    assert!(validation_result.is_err());
    assert_eq!(
        validation_result.err(),
        Some("Invalid H target: target index out of bounds")
    );

    let execution_result = engine.execute(&invalid_circuit);
    assert!(execution_result.is_err());
}

#[test]
fn test_deterministic_sampler_seeding() {
    let mut engine_a = StatevectorEngine::new(2, 1024 * 1024).unwrap();
    let mut engine_b = StatevectorEngine::new(2, 1024 * 1024).unwrap();

    let mut circuit = Circuit::new(2);
    circuit.h(0);
    circuit.cx(0, 1);

    engine_a.execute(&circuit).unwrap();
    engine_b.execute(&circuit).unwrap();

    let config_a = SampleConfig {
        shots: 500,
        seed: 1337,
    };
    let config_b = SampleConfig {
        shots: 500,
        seed: 1337,
    };

    let res_a = engine_a.sample(config_a).unwrap();
    let res_b = engine_b.sample(config_b).unwrap();

    assert_eq!(res_a.counts, res_b.counts);
}

#[test]
fn test_out_of_bounds_shots_protection() {
    let mut engine = StatevectorEngine::new(2, 1024 * 1024).unwrap();
    let circuit = Circuit::new(2);
    engine.execute(&circuit).unwrap();

    let too_many_shots = engine.sample(SampleConfig {
        shots: 10_000_001,
        seed: 42,
    });
    assert!(too_many_shots.is_err());
    assert_eq!(
        too_many_shots.err(),
        Some("Shot count outside allowed range")
    );

    let zero_shots = engine.sample(SampleConfig { shots: 0, seed: 42 });
    assert!(zero_shots.is_err());
    assert_eq!(zero_shots.err(), Some("Shot count outside allowed range"));
}

#[cfg(feature = "test-utils")]
#[test]
fn test_probability_normalization_failure_interceptor() {
    let mut engine = StatevectorEngine::new(2, 1024 * 1024).unwrap();

    engine
        .inject_test_state(0, num_complex::Complex32::new(10.0, 0.0))
        .unwrap();

    let sampling_outcome = engine.sample(SampleConfig { shots: 100, seed: 42 });
    assert!(sampling_outcome.is_err());
    assert_eq!(
        sampling_outcome.err(),
        Some("Statevector probability normalization failure")
    );
}

#[cfg(feature = "test-utils")]
#[test]
fn test_non_finite_normalization_rejection() {
    let mut engine = StatevectorEngine::new(2, 1024 * 1024).unwrap();

    // Inject an infinite amplitude to force a non-finite norm
    engine
        .inject_test_state(0, num_complex::Complex32::new(f32::INFINITY, 0.0))
        .unwrap();

    let circuit = Circuit::new(2);
    let result = engine.execute(&circuit);

    assert!(result.is_err());
    assert_eq!(result.err(), Some("Statevector norm is not finite"));
}
