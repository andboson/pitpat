// The page's one WebGL renderer: a canvas keeps one context, and both 3D views draw on the same canvas.
import * as THREE from './vendor/three/three.module.min.js';

let renderer;

// rendererFor gives the renderer of canvas. It throws when the browser has no WebGL.
export function rendererFor(canvas) {
  renderer ??= new THREE.WebGLRenderer({ canvas, antialias: true, powerPreference: 'high-performance' });
  renderer.shadowMap.enabled = true;
  renderer.shadowMap.type = THREE.PCFShadowMap;
  renderer.toneMapping = THREE.ACESFilmicToneMapping; // of the lit scenery; the skies keep their own colours
  return renderer;
}
