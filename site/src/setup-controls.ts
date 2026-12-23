import { bindSetup } from '@locker-room-tools/web-kit/setup';
for (const template of document.querySelectorAll<HTMLTemplateElement>('template[data-guide]')) {
  document.getElementById(template.dataset.guide!)?.replaceChildren(template.content);
}
const params = new URLSearchParams(location.search);
const packageChoice = document.querySelector<HTMLSelectElement>('[data-setup="install"] select');
const integration = document.querySelector<HTMLElement>('[data-setup="integration"]');
if (packageChoice) {
  packageChoice.value = params.get('package') === 'cli' ? 'cli' : 'mcp';
  packageChoice.parentElement!.hidden = false;
}
const guide = document.querySelector<HTMLAnchorElement>('#quick-install .guide');
for (const setup of document.querySelectorAll<HTMLElement>('[data-setup]')) {
  const group = setup.dataset.setup!;
  const controls = setup.querySelector<HTMLElement>('[role="group"]')!;
  const buttons = Array.from(controls.querySelectorAll('button'));
  const panels = setup.querySelectorAll<HTMLElement>('[data-option]');
  function select(id: string) {
    if (group === 'service') {
      const validation = integration?.querySelector('#integration-cli code');
      const code = setup.querySelector<HTMLElement>('[data-preset="' + CSS.escape(id) + '"]')?.dataset.validation;
      if (validation && code) validation.textContent = code;
    }
    if (group === 'integration' && packageChoice && packageChoice.value !== id) {
      packageChoice.value = id;
      packageChoice.dispatchEvent(new Event('change'));
    }
    if (group === 'install' && packageChoice) {
      const cli = packageChoice.value === 'cli';
      for (const panel of panels) {
        const code = panel.querySelector('code')!;
        code.dataset.base ??= code.textContent!;
        code.textContent = code.dataset.base + (panel.dataset.option === 'windows'
          ? (cli ? ' -NonInteractive' : ' -Mcp') : (cli ? ' --non-interactive' : ' --mcp'));
      }
      if (guide) guide.search = new URLSearchParams({ install: id, package: packageChoice.value }).toString();
      if (integration?.querySelector('button[aria-pressed="true"]')) {
        integration.querySelector<HTMLButtonElement>('button[value="' + packageChoice.value + '"]')?.click();
      }
    }
  }
  if (group === 'install' && packageChoice) {
    packageChoice.addEventListener('change', () => select(buttons.find(button => button.ariaPressed === 'true')!.value));
  }
  const requested = group === 'integration' ? packageChoice?.value :
    group === 'install' && location.hash === '#windows-powershell' ? 'windows' : params.get(group);
  bindSetup(setup, { initial: requested, onSelect: select });
}

const sidebar = document.querySelector('.right-sidebar-panel .sl-container');
if (sidebar && integration) {
  const summary = document.createElement('div');
  summary.className = 'setup-summary';
  summary.setAttribute('data-pagefind-ignore', '');
  summary.innerHTML = '<strong>Your setup</strong><dl></dl>';
  const list = summary.querySelector('dl')!;
  sidebar.append(summary);
  function syncSummary() {
    list.replaceChildren();
    for (const choice of document.querySelectorAll<HTMLButtonElement>('[data-setup] button[aria-pressed="true"]')) {
      if (choice.closest('[hidden]')) continue;
      const term = document.createElement('dt');
      const value = document.createElement('dd');
      term.textContent = choice.parentElement!.ariaLabel;
      value.textContent = choice.textContent;
      list.append(term, value);
    }
  }
  syncSummary();
  document.addEventListener('click', event => {
    if (event.target instanceof Element && event.target.closest('[data-setup] button[value]')) syncSummary();
  });
}
