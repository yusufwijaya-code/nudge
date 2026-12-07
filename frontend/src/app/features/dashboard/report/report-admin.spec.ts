import { signal } from '@angular/core';
import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { BehaviorSubject, of } from 'rxjs';
import { ReportComponent } from './report.component';
import { AdminService, UserRow } from '../../../core/services/admin.service';
import { AuthService, CurrentUser } from '../../../core/services/auth.service';
import { BoardContextService } from '../../../core/services/board-context.service';
import { ReportProgress, TimeReport, thisMonth } from '../../../core/services/report.service';
import { ToastService } from '../../../core/ui/toast.service';

const row = (userId: number, email: string, userName: string): UserRow => ({
  userId, email, userName, flagActive: true, createdDate: '', jiraAccountId: 'acc', hasCredential: false, credentialMasked: '',
  chatAppActivated: false, chatAppActivatedDate: null, chatSender: null, effectiveChatSender: 'operator', isAdmin: false, isOwner: false,
});

const REPORT = {
  generatedAt: '2026-11-27T09:15:00+07:00', userName: 'Benni Simarmata', userEmail: 'benni.simarmata@esb.co.id', boardId: 0, boardName: 'Semua board',
  projects: ['CORE'], from: '2026-11-01', to: '2026-11-27', capPercent: 12, statuses: {},
  summary: { ticketCount: 0, scoredCount: 0, withinCount: 0, estimateSeconds: 0, rawSeconds: 0, deductedSeconds: 0, countedSeconds: 0, aggregateDeviationPercent: 0, scorePercent: 0, achievementPercent: 0, withinPercent: 0, within: false },
  deductions: [], tickets: [], excluded: [], truncated: false,
} as TimeReport;

const progress = (over: Partial<ReportProgress>): ReportProgress => ({
  id: 'job1', state: 'running', step: 0, steps: ['a', 'b', 'c', 'd', 'e'], done: 0, total: 0, percent: 0,
  params: { from: '2026-11-01', to: '2026-11-27', boardId: 0 }, ...over,
});

describe('ReportComponent › pilih user (admin)', () => {
  let fixture: ComponentFixture<ReportComponent>;
  let http: HttpTestingController;
  let me: BehaviorSubject<CurrentUser | null>;
  let admin: jasmine.SpyObj<AdminService>;
  const q = (s: string) => fixture.nativeElement.querySelector(s) as HTMLElement | null;
  const jobs = (r: { url: string }) => r.url.endsWith('/api/dashboard/reports/jobs');
  const state = () => fixture.componentInstance as unknown as { viewUserId: { set(v: number | null): void } };

  function setup(user: CurrentUser) {
    me = new BehaviorSubject<CurrentUser | null>(user);
    admin = jasmine.createSpyObj('AdminService', ['listUsers']);
    admin.listUsers.and.returnValue(of({ users: [row(1, 'yusuf.wijaya@esb.co.id', 'Yusuf Wijaya'), row(5, 'benni.simarmata@esb.co.id', 'Benni Simarmata')] }));
    TestBed.configureTestingModule({
      imports: [ReportComponent],
      providers: [
        provideHttpClient(), provideHttpClientTesting(),
        { provide: ToastService, useValue: jasmine.createSpyObj('ToastService', ['success', 'error', 'info']) },
        { provide: AuthService, useValue: { currentUser$: me } },
        { provide: AdminService, useValue: admin },
        { provide: BoardContextService, useValue: { selectedId: signal<number | null>(26), selected: () => ({ boardId: 26, name: 'ESB Core Board' }) } },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(ReportComponent);
    fixture.detectChanges();
  }

  it('shows no user picker, and never loads the user list, for a regular user', () => {
    setup({ email: 'dev@esb.co.id', isAdmin: false, isOwner: false });
    expect(q('[data-user-field]')).toBeNull();
    expect(admin.listUsers).not.toHaveBeenCalled();
  });

  it('shows the user picker to an admin, without listing the admin themselves twice', () => {
    setup({ email: 'yusuf.wijaya@esb.co.id', isAdmin: true, isOwner: true });
    expect(q('[data-user-field]')).not.toBeNull();
    expect(admin.listUsers).toHaveBeenCalledTimes(1);
    const options = (fixture.componentInstance as unknown as { userOptions(): { value: number | null; label: string }[] }).userOptions();
    expect(options.map((o) => o.value)).toEqual([null, 5]); // "Saya sendiri" + everyone but me
    expect(options[1].label).toContain('Benni Simarmata');
  });

  it("runs another user's report on all their boards and says so", fakeAsync(() => {
    setup({ email: 'yusuf.wijaya@esb.co.id', isAdmin: true, isOwner: true });
    state().viewUserId.set(5);
    fixture.detectChanges();
    expect(q('[data-board]')!.textContent).toContain('Semua board'); // not the navbar board
    expect(q('[data-user-hint]')!.textContent).toContain('Benni Simarmata');

    (q('[data-show]') as HTMLButtonElement).click();
    const start = http.expectOne((r) => r.method === 'POST' && jobs(r));
    expect(start.request.body).toEqual({ from: thisMonth().from, to: thisMonth().to, boardId: 0, userId: 5 });
    start.flush(progress({}));
    tick(600);
    http.expectOne((r) => r.url.endsWith('/reports/jobs/job1')).flush(progress({ state: 'done', step: 4, percent: 100, report: REPORT }));
    fixture.detectChanges();
    tick(500);
    fixture.detectChanges();

    expect(q('[data-report-user]')!.textContent).toContain('Benni Simarmata');
    expect(q('[data-user-stale]')).toBeNull();
  }));

  it('warns when the user is switched after a report was shown', fakeAsync(() => {
    setup({ email: 'yusuf.wijaya@esb.co.id', isAdmin: true, isOwner: true });
    state().viewUserId.set(5);
    fixture.detectChanges();
    (q('[data-show]') as HTMLButtonElement).click();
    http.expectOne((r) => r.method === 'POST' && jobs(r)).flush(progress({}));
    tick(600);
    http.expectOne((r) => r.url.endsWith('/reports/jobs/job1')).flush(progress({ state: 'done', step: 4, percent: 100, report: REPORT }));
    tick(500);

    state().viewUserId.set(null);
    fixture.detectChanges();
    expect(q('[data-user-stale]')!.textContent).toContain('Benni Simarmata');
  }));

  it('sends no userId for the admin\'s own report', fakeAsync(() => {
    setup({ email: 'yusuf.wijaya@esb.co.id', isAdmin: true, isOwner: true });
    (q('[data-show]') as HTMLButtonElement).click();
    const start = http.expectOne((r) => r.method === 'POST' && jobs(r));
    expect(start.request.body).toEqual({ from: thisMonth().from, to: thisMonth().to, boardId: 26 });
    start.flush(progress({ state: 'cancelled' }));
    tick(600);
    http.match((r) => r.url.endsWith('/reports/jobs/job1')).forEach((r) => r.flush(progress({ state: 'cancelled' })));
  }));
});
