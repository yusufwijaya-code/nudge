import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { of, throwError } from 'rxjs';
import { AddUserDialogComponent } from './add-user-dialog.component';
import { AdminService, UserRow } from '../../../core/services/admin.service';
import { ChatAppService } from '../../../core/services/chat-app.service';

const row = { userId: 9, email: 'benni.simarmata@esb.co.id' } as UserRow;

describe('AddUserDialogComponent', () => {
  let fixture: ComponentFixture<AddUserDialogComponent>;
  let admin: jasmine.SpyObj<AdminService>;
  let created: UserRow[];
  let closed: number;

  beforeEach(async () => {
    admin = jasmine.createSpyObj('AdminService', ['addUser']);
    TestBed.configureTestingModule({
      imports: [AddUserDialogComponent],
      providers: [
        { provide: AdminService, useValue: admin },
        { provide: ChatAppService, useValue: { status: signal({ operatorName: 'Yusuf Wijaya' }) } },
      ],
    });
    fixture = TestBed.createComponent(AddUserDialogComponent);
    created = [];
    closed = 0;
    fixture.componentInstance.created.subscribe((u) => created.push(u));
    fixture.componentInstance.closed.subscribe(() => closed++);
    fixture.detectChanges();
    await fixture.whenStable(); // NgForm registers its ngModel controls in a microtask
  });

  const q = <T extends HTMLElement>(sel: string) => fixture.nativeElement.querySelector(sel) as T;
  const type = (sel: string, value: string) => {
    const el = q<HTMLInputElement>(sel);
    el.value = value;
    el.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };
  const cmp = () => fixture.componentInstance as unknown as { sender: { set(v: string): void } };
  const submit = () => {
    q<HTMLButtonElement>('[data-au-submit]').click();
    fixture.detectChanges();
  };

  it('cannot submit without an email', () => {
    expect(q<HTMLButtonElement>('[data-au-submit]').disabled).toBeTrue();
    type('[data-au-email]', 'benni.simarmata@esb.co.id');
    expect(q<HTMLButtonElement>('[data-au-submit]').disabled).toBeFalse();
  });

  it('needs a DM space ID for the operator sender', () => {
    type('[data-au-email]', 'benni.simarmata@esb.co.id');
    cmp().sender.set('operator');
    fixture.detectChanges();
    expect(q<HTMLButtonElement>('[data-au-submit]').disabled).toBeTrue();
    type('[data-au-space]', '5PPpiCAAAAE');
    expect(q<HTMLButtonElement>('[data-au-submit]').disabled).toBeFalse();
  });

  it('sends the form and emits the new user', () => {
    admin.addUser.and.returnValue(of(row));
    type('[data-au-email]', ' benni.simarmata@esb.co.id ');
    type('[data-au-name]', 'Benni');
    type('[data-au-space]', '5PPpiCAAAAE');
    cmp().sender.set('operator');
    fixture.detectChanges();
    submit();

    expect(admin.addUser).toHaveBeenCalledWith({
      email: 'benni.simarmata@esb.co.id', name: 'Benni', dmSpaceId: '5PPpiCAAAAE', sender: 'operator', jiraAccountId: undefined,
    });
    expect(created).toEqual([row]);
  });

  it('asks for the Jira account ID when Jira has no match, then resends with it', async () => {
    admin.addUser.and.returnValues(
      throwError(() => ({ status: 422, error: { error: 'akun Jira dengan email ini tidak ditemukan', code: 'jira_account_not_found' } })),
      of(row),
    );
    type('[data-au-email]', 'benni.simarmata@esb.co.id');
    submit();
    await fixture.whenStable(); // the new field's ngModel registers in a microtask

    expect(q('[data-au-account-field]')).not.toBeNull();
    expect(q('[data-au-error]').textContent).toContain('tidak ditemukan');
    expect(q<HTMLButtonElement>('[data-au-submit]').disabled).toBeTrue(); // the ID is required now

    type('[data-au-account]', '712020:manual');
    submit();
    expect(admin.addUser.calls.mostRecent().args[0].jiraAccountId).toBe('712020:manual');
    expect(created).toEqual([row]);
  });

  it('shows the server message and stays open on a conflict', () => {
    admin.addUser.and.returnValue(throwError(() => ({ status: 409, error: { error: 'email sudah terdaftar' } })));
    type('[data-au-email]', 'benni.simarmata@esb.co.id');
    submit();
    expect(q('[data-au-error]').textContent).toContain('email sudah terdaftar');
    expect(q('[data-au-account-field]')).toBeNull();
    expect(created).toEqual([]);
    expect(q<HTMLButtonElement>('[data-au-submit]').disabled).toBeFalse(); // can fix and retry
  });

  it('closes on Batal', () => {
    q<HTMLButtonElement>('[data-au-cancel]').click();
    expect(closed).toBe(1);
  });
});
