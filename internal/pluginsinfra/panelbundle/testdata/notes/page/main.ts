import { connect } from '@conduit/plugin/html';
import { greeting } from './greeting.js';

const conduit = await connect();
const status: HTMLElement = document.getElementById('status')!;

const show = () => {
  status.textContent = `${greeting} ${conduit.theme.colorScheme}`;
};
conduit.onTheme(show);
show();
