import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';
import { initRuntimeConfig } from './lib/runtimeConfig';

async function start() {
  await initRuntimeConfig();
  mount(App, {
    target: document.getElementById('app')!,
  });
}

start();
