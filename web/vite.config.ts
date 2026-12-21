import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

/**
 * Generates pre-compressed .gz siblings for built JS/CSS/SVG assets (> 1 KB)
 * so Go's internal/web handler can serve them directly over plain HTTP LAN.
 */
function precompressGzipPlugin(): Plugin {
  return {
    name: 'cat-precompress-gzip',
    apply: 'build',
    closeBundle() {
      const distDir = path.resolve(__dirname, 'dist');
      if (!fs.existsSync(distDir)) return;

      const exts = new Set(['.js', '.css', '.svg', '.json']);
      const walk = (dir: string) => {
        for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
          const full = path.join(dir, entry.name);
          if (entry.isDirectory()) {
            walk(full);
            continue;
          }
          const ext = path.extname(entry.name).toLowerCase();
          if (!exts.has(ext)) continue;
          const raw = fs.readFileSync(full);
          if (raw.length < 1024) continue;
          const gz = zlib.gzipSync(raw, { level: 9 });
          if (gz.length < raw.length) {
            fs.writeFileSync(full + '.gz', gz);
          }
        }
      };
      walk(distDir);
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), precompressGzipPlugin()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/media': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
      '/gladi': 'http://127.0.0.1:8080',
      '/qr': 'http://127.0.0.1:8080',
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      input: {
        main: path.resolve(__dirname, 'index.html'),
        panel: path.resolve(__dirname, 'panel/index.html'),
      },
      output: {
        manualChunks: {
          katex: ['katex'],
        },
      },
    },
  },
});
