'use client';

import { useEffect, useRef } from 'react';
import * as THREE from 'three';
import type { AvatarMood, AvatarSpec } from '@/lib/avatar';

interface Props {
  spec: AvatarSpec;
  mood?: AvatarMood;
  compact?: boolean;
  className?: string;
}

const QUALITY: Record<string, { dpr: number; antialias: boolean; particles: number }> = {
  ultra: { dpr: 2, antialias: true, particles: 1 },
  high: { dpr: 1.75, antialias: true, particles: 0.8 },
  balanced: { dpr: 1.4, antialias: true, particles: 0.6 },
  performance: { dpr: 1, antialias: false, particles: 0.35 },
  mobile: { dpr: 0.8, antialias: false, particles: 0.25 },
};

function glowTexture(): THREE.CanvasTexture {
  const canvas = document.createElement('canvas');
  canvas.width = 64;
  canvas.height = 64;
  const context = canvas.getContext('2d');
  if (context) {
    const gradient = context.createRadialGradient(32, 32, 0, 32, 32, 32);
    gradient.addColorStop(0, 'rgba(255,255,255,1)');
    gradient.addColorStop(0.35, 'rgba(255,255,255,0.5)');
    gradient.addColorStop(1, 'rgba(255,255,255,0)');
    context.fillStyle = gradient;
    context.fillRect(0, 0, 64, 64);
  }
  const texture = new THREE.CanvasTexture(canvas);
  texture.needsUpdate = true;
  return texture;
}

// AvatarStage is a real WebGL scene built with three.js. Nothing here is a CSS
// animation or a pre-rendered image: the character, lights, particles and
// scanline shader are drawn every frame by the GPU.
export default function AvatarStage({ spec, mood = 'idle', compact = false, className = '' }: Props) {
  const host = useRef<HTMLDivElement | null>(null);
  const moodRef = useRef<AvatarMood>(mood);
  moodRef.current = mood;

  useEffect(() => {
    const mount = host.current;
    if (!mount) return;
    const reducedMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false;
    const quality = QUALITY[spec.quality] ?? QUALITY.balanced;
    const palette = {
      primary: new THREE.Color(spec.palette.primary),
      secondary: new THREE.Color(spec.palette.secondary),
      accent: new THREE.Color(spec.palette.accent),
      glow: new THREE.Color(spec.palette.glow),
    };

    const scene = new THREE.Scene();
    const camera = new THREE.PerspectiveCamera(34, 1, 0.1, 60);
    const renderer = new THREE.WebGLRenderer({
      antialias: quality.antialias,
      alpha: true,
      powerPreference: 'high-performance',
    });
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, compact ? 1.5 : quality.dpr));
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.1;
    renderer.domElement.style.display = 'block';
    renderer.domElement.style.width = '100%';
    renderer.domElement.style.height = '100%';
    renderer.domElement.setAttribute('aria-hidden', 'true');
    mount.appendChild(renderer.domElement);
    mount.dataset.avatarEngine = renderer.capabilities.isWebGL2 ? 'webgl2' : 'webgl1';
    mount.dataset.avatarForm = spec.form;

    const rig = new THREE.Group();
    scene.add(rig);

    const shell = new THREE.MeshStandardMaterial({
      color: palette.primary,
      metalness: spec.form === 'android' ? 0.85 : spec.form === 'liquid' ? 0.95 : 0.25,
      roughness: spec.form === 'android' ? 0.25 : spec.form === 'liquid' ? 0.06 : 0.45,
      emissive: palette.glow,
      emissiveIntensity: spec.form === 'android' ? 0.16 : 0.08,
    });
    const secondary = new THREE.MeshStandardMaterial({
      color: palette.secondary,
      metalness: 0.4,
      roughness: 0.5,
    });
    const trim = new THREE.MeshStandardMaterial({
      color: palette.accent,
      emissive: palette.accent,
      emissiveIntensity: 1.1,
      roughness: 0.3,
      metalness: 0.2,
    });
    const eyeMaterial = new THREE.MeshStandardMaterial({
      color: palette.glow,
      emissive: palette.glow,
      emissiveIntensity: 2.2,
      roughness: 0.15,
    });
    const shellMaterial = new THREE.MeshStandardMaterial({
      color: palette.primary,
      transparent: true,
      opacity: spec.form === 'hologram' ? 0.28 : 0.5,
      emissive: palette.glow,
      emissiveIntensity: 0.35,
      roughness: 0.2,
      metalness: 0.1,
      depthWrite: false,
      side: THREE.DoubleSide,
    });

    const geometries: THREE.BufferGeometry[] = [];
    const materials: THREE.Material[] = [shell, secondary, trim, eyeMaterial, shellMaterial];
    const track = <T extends THREE.BufferGeometry>(geometry: T): T => {
      geometries.push(geometry);
      return geometry;
    };

    const head = new THREE.Group();
    const eyeGroup = new THREE.Group();
    const arms: { left: THREE.Group; right: THREE.Group } = { left: new THREE.Group(), right: new THREE.Group() };
    let orbRings: THREE.Mesh[] = [];
    let liquidMesh: THREE.Mesh | null = null;
    let scanMaterial: THREE.ShaderMaterial | null = null;
    let baseY = 0;

    const frameScale = spec.build.frame === 'slim' ? 0.86 : spec.build.frame === 'athletic' ? 1.1 : spec.build.frame === 'heavy' ? 1.2 : 1;

    function buildHumanoid() {
      const hip = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.2, 0.14, 6, 16)), shell);
      hip.position.y = 0.9;
      rig.add(hip);

      for (const side of [-1, 1]) {
        const leg = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.085, 0.5, 6, 12)), secondary);
        leg.position.set(side * 0.12, 0.5, 0);
        rig.add(leg);
        const boot = new THREE.Mesh(track(new THREE.BoxGeometry(0.16, 0.1, 0.28)), shell);
        boot.position.set(side * 0.12, 0.16, 0.05);
        rig.add(boot);
        const shoulder = new THREE.Group();
        shoulder.position.set(side * (0.3 * frameScale), 1.32, 0);
        const upper = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.065, 0.34, 6, 12)), secondary);
        upper.position.y = -0.18;
        shoulder.add(upper);
        const forearm = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.055, 0.3, 6, 12)), shell);
        forearm.position.y = -0.52;
        shoulder.add(forearm);
        const cuff = new THREE.Mesh(track(new THREE.TorusGeometry(0.07, 0.012, 8, 20)), trim);
        cuff.rotation.x = Math.PI / 2;
        cuff.position.y = -0.68;
        shoulder.add(cuff);
        rig.add(shoulder);
        if (side < 0) arms.left = shoulder;
        else arms.right = shoulder;
      }

      const torso = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.25 * frameScale, 0.4, 8, 20)), shell);
      torso.position.y = 1.15;
      rig.add(torso);
      const chestRing = new THREE.Mesh(track(new THREE.TorusGeometry(0.2 * frameScale, 0.012, 8, 48)), trim);
      chestRing.position.y = 1.22;
      chestRing.rotation.x = Math.PI / 2;
      rig.add(chestRing);
      const belt = new THREE.Mesh(track(new THREE.TorusGeometry(0.19, 0.018, 8, 40)), trim);
      belt.position.y = 0.92;
      belt.rotation.x = Math.PI / 2;
      rig.add(belt);

      const neck = new THREE.Mesh(track(new THREE.CylinderGeometry(0.06, 0.07, 0.12, 12)), secondary);
      neck.position.y = 1.46;
      rig.add(neck);

      head.position.y = 1.64;
      head.add(new THREE.Mesh(track(new THREE.SphereGeometry(0.23, 32, 24)), shell));
      if (spec.build.hair === 'crest') {
        const crest = new THREE.Mesh(track(new THREE.ConeGeometry(0.16, 0.3, 12)), trim);
        crest.position.set(0, 0.19, -0.02);
        crest.rotation.x = -0.14;
        head.add(crest);
      } else if (spec.build.hair === 'long') {
        const hair = new THREE.Mesh(track(new THREE.SphereGeometry(0.245, 24, 18)), secondary);
        hair.scale.set(1.02, 1.1, 1.02);
        hair.position.y = 0.06;
        hair.position.z = -0.04;
        head.add(hair);
      } else if (spec.build.hair === 'short') {
        const cap = new THREE.Mesh(track(new THREE.SphereGeometry(0.235, 24, 12, 0, Math.PI * 2, 0, Math.PI / 2.4)), secondary);
        cap.position.y = 0.04;
        head.add(cap);
      }

      if (spec.build.eyes === 'visor') {
        const visor = new THREE.Mesh(track(new THREE.BoxGeometry(0.3, 0.07, 0.05)), eyeMaterial);
        visor.position.set(0, 0.02, 0.2);
        head.add(visor);
      } else if (spec.build.eyes !== 'none') {
        for (const side of [-1, 1]) {
          const eye = new THREE.Mesh(track(new THREE.SphereGeometry(0.035, 16, 12)), spec.build.eyes === 'glow' ? eyeMaterial : secondary);
          eye.position.set(side * 0.08, 0.02, 0.2);
          eyeGroup.add(eye);
        }
        if (spec.build.eyes === 'glow') {
          for (const side of [-1, 1]) {
            const halo = new THREE.Mesh(track(new THREE.SphereGeometry(0.06, 12, 10)), new THREE.MeshBasicMaterial({
              color: palette.glow,
              transparent: true,
              opacity: 0.22,
              blending: THREE.AdditiveBlending,
              depthWrite: false,
            }));
            halo.position.set(side * 0.08, 0.02, 0.2);
            eyeGroup.add(halo);
          }
        }
        head.add(eyeGroup);
      }
      rig.add(head);
      rig.scale.setScalar(spec.build.height);

      if (spec.form === 'android') {
        for (const side of [-1, 1]) {
          const plate = new THREE.Mesh(track(new THREE.BoxGeometry(0.16, 0.1, 0.2)), trim);
          plate.position.set(side * (0.28 * frameScale), 1.4, 0);
          rig.add(plate);
        }
        const antenna = new THREE.Mesh(track(new THREE.CylinderGeometry(0.008, 0.008, 0.24, 8)), trim);
        antenna.position.set(0.16, 1.86, 0);
        rig.add(antenna);
        const tip = new THREE.Mesh(track(new THREE.SphereGeometry(0.025, 10, 8)), eyeMaterial);
        tip.position.set(0.16, 1.99, 0);
        rig.add(tip);
      }

      if (spec.form === 'hologram') {
        const shellMesh = new THREE.Mesh(track(new THREE.CapsuleGeometry(0.3 * frameScale, 0.9, 8, 20)), shellMaterial);
        shellMesh.position.y = 1.15;
        rig.add(shellMesh);
        const halo = new THREE.Mesh(track(new THREE.TorusGeometry(0.42, 0.01, 8, 64)), trim);
        halo.position.y = 1.5;
        halo.rotation.x = 1.25;
        rig.add(halo);
      }
      baseY = 0;
    }

    function buildOrb() {
      const core = new THREE.Mesh(
        track(new THREE.IcosahedronGeometry(0.34, 2)),
        new THREE.MeshStandardMaterial({ color: palette.primary, emissive: palette.glow, emissiveIntensity: 1.2, roughness: 0.2, metalness: 0.5, flatShading: true }),
      );
      core.position.y = 1.2;
      rig.add(core);
      const wire = new THREE.Mesh(
        track(new THREE.IcosahedronGeometry(0.54, 3)),
        new THREE.MeshBasicMaterial({ color: palette.accent, wireframe: true, transparent: true, opacity: 0.35 }),
      );
      wire.position.y = 1.2;
      rig.add(wire);
      const outer = new THREE.Mesh(
        track(new THREE.SphereGeometry(0.46, 48, 32)),
        new THREE.MeshPhysicalMaterial({
          color: palette.primary,
          metalness: 0.2,
          roughness: 0.08,
          transmission: 0.55,
          thickness: 0.6,
          transparent: true,
          opacity: 0.55,
          emissive: palette.glow,
          emissiveIntensity: 0.4,
        }),
      );
      outer.position.y = 1.2;
      rig.add(outer);
      orbRings = [];
      for (let index = 0; index < 3; index += 1) {
        const ring = new THREE.Mesh(track(new THREE.TorusGeometry(0.66 + index * 0.08, 0.008, 8, 72)), trim);
        ring.position.y = 1.2;
        ring.rotation.set(Math.PI / 2 + index * 0.5, index * 0.7, 0);
        rig.add(ring);
        orbRings.push(ring);
      }
      baseY = 0;
    }

    function buildLiquid() {
      const blob = new THREE.Mesh(
        track(new THREE.SphereGeometry(0.5, 64, 48)),
        new THREE.MeshStandardMaterial({ color: palette.primary, metalness: 0.98, roughness: 0.05, emissive: palette.glow, emissiveIntensity: 0.18 }),
      );
      blob.position.y = 1.1;
      rig.add(blob);
      liquidMesh = blob;
      const inner = new THREE.Mesh(track(new THREE.IcosahedronGeometry(0.2, 1)), trim);
      inner.position.y = 1.1;
      rig.add(inner);
      baseY = 0;
    }

    if (spec.form === 'orb') buildOrb();
    else if (spec.form === 'liquid') buildLiquid();
    else buildHumanoid();

    if (spec.effects.scanlines && spec.form !== 'orb') {
      scanMaterial = new THREE.ShaderMaterial({
        transparent: true,
        depthWrite: false,
        blending: THREE.AdditiveBlending,
        uniforms: { uTime: { value: 0 }, uColor: { value: palette.glow } },
        vertexShader: 'varying vec2 vUv; void main() { vUv = uv; gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0); }',
        fragmentShader: `
          varying vec2 vUv;
          uniform float uTime;
          uniform vec3 uColor;
          void main() {
            float bands = abs(fract(vUv.y * 22.0 - uTime * 0.35) - 0.5);
            float line = smoothstep(0.02, 0.12, bands);
            float edge = smoothstep(0.0, 0.12, vUv.y) * smoothstep(0.0, 0.12, 1.0 - vUv.y);
            gl_FragColor = vec4(uColor, (1.0 - line) * 0.10 * edge);
          }
        `,
      });
      const shellMesh = new THREE.Mesh(track(new THREE.CylinderGeometry(0.5, 0.42, 1.9, 32, 1, true)), scanMaterial);
      shellMesh.position.y = 1.15;
      rig.add(shellMesh);
    }

    // Lights
    scene.add(new THREE.HemisphereLight(0x8fb3ff, 0x0b0f14, 0.75));
    const key = new THREE.DirectionalLight(0xffffff, 1.35);
    key.position.set(2.2, 3.2, 2.4);
    scene.add(key);
    const rim = new THREE.PointLight(palette.glow, 2.2, 8);
    rim.position.set(-1.8, 1.8, -1.6);
    scene.add(rim);
    const fill = new THREE.PointLight(palette.accent, 1.1, 6);
    fill.position.set(1.4, 0.9, 1.8);
    scene.add(fill);

    // Floor / background
    if (spec.background === 'grid') {
      const grid = new THREE.GridHelper(9, 24, palette.accent, palette.secondary);
      grid.position.y = -0.01;
      (grid.material as THREE.Material).transparent = true;
      (grid.material as THREE.Material).opacity = 0.22;
      scene.add(grid);
    }
    if (spec.background === 'nebula') {
      const count = 500;
      const positions = new Float32Array(count * 3);
      for (let index = 0; index < count; index += 1) {
        positions[index * 3] = (Math.random() - 0.5) * 14;
        positions[index * 3 + 1] = Math.random() * 7 - 0.5;
        positions[index * 3 + 2] = (Math.random() - 0.5) * 12 - 3;
      }
      const geometry = track(new THREE.BufferGeometry());
      geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
      scene.add(new THREE.Points(geometry, new THREE.PointsMaterial({ color: 0xdfe8ff, size: 0.035, transparent: true, opacity: 0.75, sizeAttenuation: true })));
    }
    const floor = new THREE.Mesh(
      track(new THREE.CircleGeometry(2.2, 48)),
      new THREE.MeshStandardMaterial({ color: 0x05070a, metalness: 0.4, roughness: 0.8, transparent: true, opacity: 0.55 }),
    );
    floor.rotation.x = -Math.PI / 2;
    floor.position.y = -0.02;
    scene.add(floor);
    scene.add(new THREE.AmbientLight(0x1a2333, 0.6));

    // Particle field
    let particleField: THREE.Points | null = null;
    if (spec.effects.particles && spec.effects.particles_count > 0) {
      const count = Math.max(24, Math.round(spec.effects.particles_count * quality.particles * (compact ? 0.6 : 1)));
      const positions = new Float32Array(count * 3);
      const speeds = new Float32Array(count);
      for (let index = 0; index < count; index += 1) {
        const radius = 0.7 + Math.random() * 1.15;
        const angle = Math.random() * Math.PI * 2;
        positions[index * 3] = Math.cos(angle) * radius;
        positions[index * 3 + 1] = 0.2 + Math.random() * 2.1;
        positions[index * 3 + 2] = Math.sin(angle) * radius;
        speeds[index] = 0.04 + Math.random() * 0.08;
      }
      const geometry = track(new THREE.BufferGeometry());
      geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
      geometry.userData.speeds = speeds;
      particleField = new THREE.Points(
        geometry,
        new THREE.PointsMaterial({
          color: palette.glow,
          size: compact ? 0.05 : 0.035,
          map: glowTexture(),
          transparent: true,
          opacity: 0.85,
          depthWrite: false,
          blending: THREE.AdditiveBlending,
          sizeAttenuation: true,
        }),
      );
      scene.add(particleField);
    }

    // Optional GLB/glTF model. A failed load keeps the procedural character.
    if (spec.model_url) {
      import('three/examples/jsm/loaders/GLTFLoader.js')
        .then(({ GLTFLoader }) => {
          if (!mount.isConnected) return;
          new GLTFLoader().load(
            spec.model_url as string,
            (gltf) => {
              if (!mount.isConnected) return;
              rig.clear();
              gltf.scene.scale.setScalar(spec.build.height);
              gltf.scene.position.y = 0;
              rig.add(gltf.scene);
              mount.dataset.avatarModel = 'loaded';
            },
            undefined,
            () => {
              mount.dataset.avatarModel = 'failed';
            },
          );
        })
        .catch(() => {
          mount.dataset.avatarModel = 'unavailable';
        });
    }

    camera.position.set(0, 1.25, compact ? 4.3 : 4.15);
    camera.lookAt(0, 0.98, 0);

    const pointer = { x: 0, y: 0 };
    function onPointer(event: PointerEvent) {
      const rect = mount.getBoundingClientRect();
      pointer.x = ((event.clientX - rect.left) / rect.width) * 2 - 1;
      pointer.y = ((event.clientY - rect.top) / rect.height) * 2 - 1;
    }
    mount.addEventListener('pointermove', onPointer);

    function resize() {
      const width = mount.clientWidth || 320;
      const height = mount.clientHeight || 320;
      renderer.setSize(width, height, false);
      camera.aspect = width / height;
      camera.updateProjectionMatrix();
    }
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(mount);

    const clock = new THREE.Clock();
    let frame = 0;
    let lastTriangles = 0;
    function animate() {
      const delta = clock.getDelta();
      const elapsed = clock.elapsedTime;
      const mood = moodRef.current;
      const speed = spec.motion.speed;
      const amplitude = spec.motion.float && !reducedMotion ? spec.motion.amplitude : 0;
      rig.position.y = baseY + Math.sin(elapsed * speed) * amplitude;
      rig.rotation.y = pointer.x * 0.32 + Math.sin(elapsed * 0.25) * 0.05;

      if (head.parent) {
        head.rotation.y = pointer.x * 0.22;
        head.rotation.x = THREE.MathUtils.clamp(-pointer.y * 0.14, -0.2, 0.2);
        head.rotation.z = Math.sin(elapsed * 0.4) * 0.02;
        const blink = elapsed % 4.6 > 4.46 ? 0.12 : 1;
        eyeGroup.scale.y = blink;
      }

      const armBase = 0.06 + Math.sin(elapsed * 0.8) * 0.015;
      arms.left.rotation.z = armBase + 0.06;
      arms.right.rotation.z = -armBase - 0.06;
      arms.left.rotation.x = 0;
      arms.right.rotation.x = 0;
      if (mood === 'speaking') {
        arms.right.rotation.x = -0.5 + Math.sin(elapsed * 5) * 0.18;
        arms.left.rotation.x = -0.15 + Math.cos(elapsed * 4) * 0.1;
      } else if (mood === 'thinking') {
        arms.right.rotation.x = -1.25;
        arms.right.rotation.z = 0.55;
        head.rotation.z += 0.06;
      } else if (mood === 'celebrating') {
        arms.left.rotation.z = 2.1;
        arms.right.rotation.z = -2.1;
        rig.position.y += Math.abs(Math.sin(elapsed * 6)) * 0.05;
      } else if (mood === 'alert') {
        trim.emissiveIntensity = 1.6 + Math.sin(elapsed * 8) * 0.7;
      } else {
        trim.emissiveIntensity = 1.1;
      }

      if (orbRings.length > 0) {
        orbRings.forEach((ring, index) => {
          ring.rotation.z += delta * (0.25 + index * 0.12);
          ring.rotation.y += delta * 0.1;
        });
      }
      if (liquidMesh) {
        const wobble = 1 + Math.sin(elapsed * 1.7) * 0.06;
        liquidMesh.scale.set(wobble, 1 / wobble, 1 + Math.sin(elapsed * 1.3) * 0.05);
      }
      if (scanMaterial) scanMaterial.uniforms.uTime.value = elapsed;
      if (particleField) {
        particleField.rotation.y = elapsed * 0.06;
        const positions = particleField.geometry.getAttribute('position') as THREE.BufferAttribute;
        const speeds = particleField.geometry.userData.speeds as Float32Array;
        for (let index = 0; index < positions.count; index += 1) {
          const y = positions.getY(index) + speeds[index] * delta;
          positions.setY(index, y > 2.4 ? 0.1 : y);
        }
        positions.needsUpdate = true;
      }

      renderer.render(scene, camera);
      if (renderer.info.render.triangles !== lastTriangles) {
        lastTriangles = renderer.info.render.triangles;
        mount.dataset.avatarTriangles = String(lastTriangles);
      }
      mount.dataset.avatarMood = mood;
      frame = requestAnimationFrame(animate);
    }
    animate();

    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
      mount.removeEventListener('pointermove', onPointer);
      geometries.forEach((geometry) => geometry.dispose());
      materials.forEach((material) => {
        const withMap = material as THREE.MeshStandardMaterial;
        withMap.map?.dispose();
        material.dispose();
      });
      scanMaterial?.dispose();
      particleField?.geometry.dispose();
      (particleField?.material as THREE.PointsMaterial | undefined)?.map?.dispose();
      (particleField?.material as THREE.PointsMaterial | undefined)?.dispose();
      floor.geometry.dispose();
      (floor.material as THREE.Material).dispose();
      renderer.dispose();
      if (renderer.domElement.parentElement === mount) mount.removeChild(renderer.domElement);
    };
  }, [spec, compact]);

  return <div ref={host} className={`relative overflow-hidden ${className}`} data-avatar-stage="three" />;
}
