// Directory navigation and project registration use the existing local Bridge.
export function mountProjectConnections(root, shell, selected) {
  root.innerHTML = `<dialog class="project-picker" aria-labelledby="project-picker-title"><header><h2 id="project-picker-title">프로젝트 열기</h2><button type="button" data-project-close aria-label="닫기">×</button></header>
    <div data-project-home><p>작업할 프로젝트 폴더를 선택하세요.</p><button type="button" class="primary" data-project-pick>폴더 선택</button>
    <h3>최근 프로젝트</h3><div data-project-recent></div></div>
    <section data-folder-browser hidden aria-label="프로젝트 폴더 선택"><p>폴더를 열어 이동한 뒤 선택하세요.</p><div class="folder-roots" data-folder-roots></div>
    <form data-folder-path-form><label for="project-folder-path">현재 폴더</label><div class="folder-path"><input id="project-folder-path" data-folder-path autocomplete="off"><button type="submit">이동</button></div></form>
    <button type="button" data-folder-parent>상위 폴더</button><div class="folder-list" data-folder-list></div>
    <div class="folder-actions"><button type="button" data-folder-cancel>돌아가기</button><button type="button" class="primary" data-folder-select>이 폴더 선택</button></div></section>
    <p data-project-status role="status" aria-live="polite"></p></dialog>`;
  const find = selector => root.querySelector(selector), dialog = find('dialog');
  let api, busy = false, records = [], directory = null, selectionGeneration = 0;
  function render() {
    for (const button of root.querySelectorAll('button:not([data-project-close])')) button.disabled = busy;
    find('[data-folder-select]').disabled = busy || !directory;
    find('[data-folder-parent]').disabled = busy || !directory?.Parent;
    const list = find('[data-project-recent]'); list.replaceChildren();
    for (const record of records) {
      const button = document.createElement('button'); button.type = 'button'; button.disabled = busy;
      const name = document.createElement('strong'), path = document.createElement('small');
      name.textContent = record.Name; path.textContent = record.Path;
      button.append(name,path); button.onclick = () => void open({Project:record.Project}); list.append(button);
    }
    if (!records.length) list.textContent = '최근에 연 프로젝트가 없습니다.';
  }
  const message = error => error.code === 'project_folder_unavailable' ? '폴더를 열 수 없습니다. 접근 가능한 Git 프로젝트 폴더를 선택하세요.' : error.status ? `프로젝트를 열지 못했습니다. 다시 시도하세요. (HTTP ${error.status})` : '프로젝트 화면을 불러오지 못했습니다. 화면을 새로고침한 뒤 다시 열어주세요.';
  async function refresh() {
    if (!api) return;
    const result = await api('/api/projects/query',{});
    if (!Array.isArray(result.Projects) || result.Projects.some(r => !r.Project || !r.Name || !r.Path)) throw Error('Invalid project list');
    records = result.Projects; render();
  }
  async function open(body) {
    if (busy || !api) return;
    const generation = ++selectionGeneration;
    busy = true; find('[data-project-status]').textContent = '프로젝트를 여는 중입니다.'; render();
    try {
      const result = await api('/api/projects/open',body);
      if (generation !== selectionGeneration) return;
      if (!result.Project || !result.Name || !result.Path) throw Error('Invalid project connection');
      await selected(result); dialog.close(); find('[data-project-status]').textContent = ''; await refresh();
    } catch (error) { if (generation === selectionGeneration) find('[data-project-status]').textContent = message(error); }
    finally { busy = false; render(); }
  }
  async function browse(path = '') {
    if (busy || !api) return;
    busy = true; find('[data-project-status]').textContent = '폴더 목록을 불러오는 중입니다.'; render();
    try {
      const result = await api('/api/projects/directories',{Path:path});
      if (!result.Path || !Array.isArray(result.Folders) || !Array.isArray(result.Roots)) throw Error('Invalid directory list');
      directory = result; find('[data-folder-path]').value = result.Path;
      find('[data-project-home]').hidden = true; find('[data-folder-browser]').hidden = false;
      const buttons = (entries, text, target) => entries.map(entry => {
        const button = document.createElement('button'); button.type = 'button'; button.textContent = text(entry);
        button.onclick = () => void browse(target(entry)); return button;
      });
      find('[data-folder-roots]').replaceChildren(...buttons(result.Roots,path=>path,path=>path));
      find('[data-folder-list]').replaceChildren(...buttons(result.Folders,folder=>folder.Name,folder=>folder.Path));
      if (!result.Folders.length) find('[data-folder-list]').textContent = '하위 폴더가 없습니다.';
      find('[data-project-status]').textContent = '';
    } catch { find('[data-project-status]').textContent = '폴더 목록을 읽지 못했습니다. 접근 가능한 다른 폴더를 선택하세요.'; }
    finally { busy = false; render(); }
  }
  shell.onOpenProject(() => {
    if (!busy) find('[data-project-status]').textContent = '';
    dialog.showModal(); find('[data-project-pick]').focus();
    void refresh().catch(error => { find('[data-project-status]').textContent = message(error); });
  });
  find('[data-project-close]').onclick = () => { selectionGeneration++; dialog.close(); };
  dialog.oncancel = () => { selectionGeneration++; };
  find('[data-project-pick]').onclick = () => void browse();
  find('[data-folder-parent]').onclick = () => void browse(directory.Parent);
  find('[data-folder-select]').onclick = () => void open({Path:directory.Path});
  find('[data-folder-path-form]').onsubmit = event => { event.preventDefault(); void browse(find('[data-folder-path]').value.trim()); };
  find('[data-folder-cancel]').onclick = () => { find('[data-folder-browser]').hidden = true; find('[data-project-home]').hidden = false; find('[data-project-status]').textContent = ''; };
  render();
  return {
    setAPI(value) { api = value; },
    async bootstrap(current, saved) {
      await refresh(); const project = records.find(r => r.Project === (saved || current));
      if (project) await open({Project:project.Project});
      else { dialog.showModal(); find('[data-project-status]').textContent = '프로젝트 폴더를 선택하세요.'; }
    },
  };
}
