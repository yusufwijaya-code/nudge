import { Component, HostListener, inject, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { AddUserInput, AdminService, UserRow } from '../../../core/services/admin.service';
import { ChatAppService } from '../../../core/services/chat-app.service';
import { IconComponent } from '../../../shared/ui/icon.component';
import { SelectComponent, SelectOption } from '../../../shared/ui/select.component';

type SenderChoice = '' | 'operator';

/**
 * Admin › User › "Tambah User": registers a user on an admin's behalf. The
 * server looks the Jira account up by email; when Jira has none (or hides
 * the email) it answers 422 jira_account_not_found and the form then asks
 * for the Jira Account ID. A DM space ID plus the operator sender is how a
 * friend outside the Nudge Chat App is reached.
 */
@Component({
  selector: 'app-add-user-dialog',
  standalone: true,
  imports: [FormsModule, IconComponent, SelectComponent],
  template: `
    <div class="modal-backdrop" (click)="cancel()">
      <div class="modal add-user-modal" role="dialog" aria-modal="true" aria-labelledby="au-title" data-add-user-dialog (click)="$event.stopPropagation()">
        <div class="au-head">
          <div class="modal-icon au-icon"><app-icon name="users" [size]="20" /></div>
          <h3 id="au-title">Tambah User</h3>
        </div>
        <form class="au-form" (submit)="$event.preventDefault(); submit()">
          <div class="field" [class.invalid]="!!fieldError()">
            <label for="au-email">Email <span class="muted">(wajib)</span></label>
            <input id="au-email" name="email" type="email" autocomplete="off" placeholder="nama@esb.co.id" data-au-email
              [ngModel]="email()" (ngModelChange)="email.set($event); needsAccountId.set(false)" [disabled]="saving()" />
          </div>
          <div class="field">
            <label for="au-name">Nama <span class="muted">(opsional, default dari email)</span></label>
            <input id="au-name" name="name" type="text" autocomplete="off" data-au-name [ngModel]="name()" (ngModelChange)="name.set($event)" [disabled]="saving()" />
          </div>
          <div class="field">
            <label for="au-space">DM space ID <span class="muted">(opsional)</span></label>
            <input id="au-space" name="space" type="text" autocomplete="off" placeholder="5PPpiCAAAAE atau spaces/5PPpiCAAAAE" data-au-space
              [ngModel]="space()" (ngModelChange)="space.set($event)" [disabled]="saving()" />
          </div>
          <div class="field">
            <span class="field-label">Pengirim pesan</span>
            <app-select name="sender" data-au-sender ariaLabel="Pengirim pesan" [options]="senderOptions()" [ngModel]="sender()" (ngModelChange)="sender.set($event)" />
            @if (sender() === 'operator') {
              <small class="muted">Pesan dikirim lewat akun {{ operatorName() }}. Wajib mengisi DM space ID.</small>
            }
          </div>
          @if (needsAccountId()) {
            <div class="field" [class.invalid]="true" data-au-account-field>
              <label for="au-account">Jira Account ID</label>
              <input id="au-account" name="account" type="text" autocomplete="off" placeholder="712020:..." data-au-account
                [ngModel]="accountId()" (ngModelChange)="accountId.set($event)" [disabled]="saving()" />
              <small class="muted">Akun Jira dengan email ini tidak ketemu otomatis (emailnya mungkin disembunyikan). Isi ID akunnya manual.</small>
            </div>
          }
          @if (fieldError()) { <p class="field-error" role="alert" data-au-error>{{ fieldError() }}</p> }
          <p class="au-note"><app-icon name="info" [size]="14" /> Notifikasi user baru mulai nonaktif sampai user (atau admin) menyalakannya.</p>
          <div class="modal-actions">
            <button type="button" class="btn btn-ghost" data-au-cancel [disabled]="saving()" (click)="cancel()">Batal</button>
            <button type="submit" class="btn btn-primary" data-au-submit [disabled]="!canSubmit()">
              @if (saving()) { Menyimpan… } @else { Tambah }
            </button>
          </div>
        </form>
      </div>
    </div>
  `,
  styles: `
    .add-user-modal { width: min(480px, 100%); max-height: calc(100dvh - 32px); overflow-y: auto; text-align: left; }
    .au-head { display: flex; align-items: center; gap: 14px; h3 { margin: 0; font-size: 1.05rem; } }
    .au-icon { flex: none; width: 44px; height: 44px; margin: 0; border-radius: 14px; }
    .au-form { display: flex; flex-direction: column; gap: 14px; margin-top: 16px; }
    .au-note { display: flex; gap: 6px; align-items: flex-start; margin: 0 !important; font-size: .78rem !important; color: var(--text-muted) !important; }
    .muted { color: var(--text-faint); font-weight: 400; }
  `,
})
export class AddUserDialogComponent {
  private admin = inject(AdminService);
  private chatApp = inject(ChatAppService);

  readonly closed = output<void>();
  readonly created = output<UserRow>();

  protected email = signal('');
  protected name = signal('');
  protected space = signal('');
  protected sender = signal<SenderChoice>('');
  protected accountId = signal('');
  protected needsAccountId = signal(false);
  protected saving = signal(false);
  protected fieldError = signal<string | null>(null);

  protected operatorName(): string {
    return this.chatApp.status()?.operatorName || 'operator';
  }

  protected senderOptions(): SelectOption<SenderChoice>[] {
    return [
      { value: '', label: 'Otomatis (Nudge setelah aktivasi)' },
      { value: 'operator', label: `Akun ${this.operatorName()} (operator)` },
    ];
  }

  protected canSubmit(): boolean {
    if (this.saving() || !this.email().trim()) return false;
    if (this.sender() === 'operator' && !this.space().trim()) return false;
    if (this.needsAccountId() && !this.accountId().trim()) return false;
    return true;
  }

  @HostListener('document:keydown.escape')
  protected cancel(): void {
    if (!this.saving()) this.closed.emit();
  }

  protected submit(): void {
    if (!this.canSubmit()) return;
    const input: AddUserInput = {
      email: this.email().trim(),
      name: this.name().trim() || undefined,
      dmSpaceId: this.space().trim() || undefined,
      sender: this.sender(),
      jiraAccountId: this.needsAccountId() ? this.accountId().trim() : undefined,
    };
    this.saving.set(true);
    this.fieldError.set(null);
    this.admin.addUser(input).subscribe({
      next: (row) => {
        this.saving.set(false);
        this.created.emit(row);
      },
      error: (err) => {
        this.saving.set(false);
        if (err?.status === 422 && err?.error?.code === 'jira_account_not_found') {
          this.needsAccountId.set(true);
        }
        this.fieldError.set(err?.error?.error ?? 'Gagal menambahkan user, coba lagi');
      },
    });
  }
}
