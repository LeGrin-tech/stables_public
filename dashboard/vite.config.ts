import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react-swc";
import { defineConfig, PluginOption } from "vite";

import sparkPlugin from "@github/spark/spark-vite-plugin";
import createIconImportProxy from "@github/spark/vitePhosphorIconProxyPlugin";
import { resolve } from 'path'

const projectRoot = process.env.PROJECT_ROOT || import.meta.dirname
const GATEWAY_PORT = process.env.GATEWAY_PORT || '8080'

// https://vite.dev/config/
export default defineConfig({
  base: '/dashboard/',
  plugins: [
    react(),
    tailwindcss(),
    // DO NOT REMOVE
    createIconImportProxy() as PluginOption,
    sparkPlugin() as PluginOption,
  ],
  resolve: {
    alias: {
      '@': resolve(projectRoot, 'src')
    }
  },
  server: {
    proxy: {
      '/admin': { target: `http://localhost:${GATEWAY_PORT}`, changeOrigin: true },
      '/v1':    { target: `http://localhost:${GATEWAY_PORT}`, changeOrigin: true },
      '/health':{ target: `http://localhost:${GATEWAY_PORT}`, changeOrigin: true },
    },
  },
});
