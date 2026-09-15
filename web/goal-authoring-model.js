export const emptyTask = (content = '') => ({ Title: '', Content: content, Predecessors: [] });
const sizeError = () => ({ Field: 'Tasks', Message: '전체 입력이 너무 큽니다. 작업 내용이나 작업 수를 줄인 뒤 다시 확인하세요.' });

// Only user text and the exact registration retry are stored, never credentials.
// The API closure follows authentication renewal for the same Project.
export class GoalAuthoring {
  constructor(project, api, changed, accepted, storage = sessionStorage) {
    Object.assign(this, { project, api, changed, accepted, storage, busy: false, templates: [], errors: [], message: '', seedTaskTemplate: true });
    this.storageKey = `theora.goal-draft:${project}`;
    this.state = 'editing';
    this.draft = { Project: project, RegistrationKey: '', Title: '', Description: '', Template: '', Tasks: [emptyTask()] };
    try {
      const saved = JSON.parse(storage.getItem(this.storageKey) || 'null');
      if (saved?.draft?.Project === project && Array.isArray(saved.draft.Tasks) && saved.draft.Tasks.length) {
        this.draft = saved.draft;
        this.seedTaskTemplate = false;
        this.state = ['pending', 'accepted'].includes(saved.state) ? 'pending' : 'editing';
        if (this.state === 'pending') this.message = '이전 등록 결과가 미확정입니다. 같은 등록의 결과를 확인하세요.';
      }
    } catch { this.message = '저장한 초안을 읽지 못했습니다. 이 화면을 닫기 전에 내용을 보관하세요.'; }
  }
  get locked() { return this.busy || this.state === 'pending' || this.state === 'accepted'; }
  taskContentTemplate() { return this.templates.find(t => t.ID === this.draft.Template)?.TaskContentTemplate || ''; }
  newTask() { return emptyTask(this.taskContentTemplate()); }
  save() {
    try { this.storage.setItem(this.storageKey, JSON.stringify({ draft: this.draft, state: this.state })); return true; }
    catch { this.message = '초안을 저장할 수 없습니다. 브라우저 저장 공간을 확인하세요. 등록은 아직 보내지 않았습니다.'; return false; }
  }
  edit() { this.state = 'editing'; this.errors = []; this.message = ''; this.save(); }
  async load() {
    if (this.busy) return;
    this.busy = true; this.changed();
    try {
      const result = await this.api('/api/authoring/templates', { Project: this.project });
      if (!Array.isArray(result.Templates) || !/^[a-f0-9]{64}$/.test(result.RegistrationKey)) throw Error();
      this.templates = result.Templates;
      if (!this.draft.RegistrationKey) this.draft.RegistrationKey = result.RegistrationKey;
      if (!this.draft.Template) this.draft.Template = result.Templates[0]?.ID || '';
      const template = this.taskContentTemplate();
      if (template && this.seedTaskTemplate) {
        this.draft = { ...this.draft, Tasks: this.draft.Tasks.map(task => task.Content.trim() ? task : { ...task, Content: template }) };
        this.seedTaskTemplate = false;
      }
      this.save();
    } catch { this.message = '작업 방식을 불러오지 못했습니다. 연결을 확인한 뒤 다시 불러오세요.'; }
    finally { this.busy = false; this.changed(); }
  }
  async preview() {
    if (this.locked) return;
    // Match the server's raw JSON body ceiling before transport so the user can
    // correct the draft even if a proxy returns a non-JSON 413 response.
    if (new TextEncoder().encode(JSON.stringify(this.draft)).byteLength > 4 * 1024 * 1024) {
      this.errors = [sizeError()]; this.state = 'editing'; this.message = ''; this.changed(); return;
    }
    this.busy = true; this.errors = []; this.message = ''; this.changed();
    try {
      const result = await this.api('/api/authoring/preview', structuredClone(this.draft));
      if (result.RegistrationKey !== this.draft.RegistrationKey) throw Error();
      this.errors = result.Errors || [];
      this.state = this.errors.length ? 'editing' : 'review';
      this.save();
    } catch (error) {
      if (error.status === 413) { this.errors = [sizeError()]; this.state = 'editing'; }
      else this.message = '구성을 확인하지 못했습니다. 연결을 확인하고 다시 시도하세요.';
    }
    finally { this.busy = false; this.changed(); }
  }
  async publish() {
    if (this.busy || !['review', 'pending'].includes(this.state)) return;
    const wasPending = this.state === 'pending';
    this.state = 'pending';
    if (!this.save()) { if (!wasPending) this.state = 'review'; this.changed(); return; }
    this.busy = true; this.message = '등록 결과를 확인하고 있습니다.'; this.changed();
    try {
      const result = await this.api('/api/authoring/publish', structuredClone(this.draft));
      if (result.RegistrationKey !== this.draft.RegistrationKey) throw Error();
      if (result.Errors?.length) {
        if (wasPending) throw Error();
        this.errors = result.Errors; this.state = 'editing'; this.message = '표시된 입력을 확인하세요.';
      } else {
        if (!result.Receipt?.GoalID || !result.Receipt?.Graph?.ID) throw Error();
        this.state = 'accepted'; this.message = '목표와 작업을 등록했습니다. 실행은 작업 범위를 선택한 뒤 별도로 승인하세요.';
      }
      this.save();
    } catch (error) {
      if (!wasPending && error.definitive) {
        this.state = error.status === 413 ? 'editing' : 'review';
        if (error.status === 413) { this.errors = [sizeError()]; this.message = ''; }
        else this.message = '등록하지 못했습니다. 연결 권한을 확인하고 다시 등록하세요.';
      } else this.message = '등록 결과가 미확정입니다. 연결 후 같은 등록의 결과를 확인하세요.';
      this.save();
    } finally { this.busy = false; this.changed(); }
    if (this.state === 'accepted') await this.accepted();
  }
  async newDraft() {
    if (this.busy || this.state === 'pending') return;
    this.seedTaskTemplate = true;
    this.draft = { Project: this.project, RegistrationKey: '', Title: '', Description: '', Template: '', Tasks: [emptyTask()] };
    this.state = 'editing'; this.errors = []; this.message = ''; this.save();
    await this.load();
  }
}
