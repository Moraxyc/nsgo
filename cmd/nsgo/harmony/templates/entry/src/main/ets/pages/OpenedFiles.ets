// Documents other apps open with this one (nsgo.yaml's file_types). Kept free
// of @kit.* imports so host tests execute this exact source directly.

// openedFile is the file URI a Want opens, or '' when it opens a link or
// nothing. One naming the app's own sandbox is refused: another app could
// not read that file, so it must not have the app read it either.
export function openedFile(uri: string | undefined, bundle: string): string {
  const scheme = 'file://';
  if (uri === undefined || !uri.toLowerCase().startsWith(scheme)) {
    return '';
  }
  const host = uri.substring(scheme.length).split('/')[0];
  return host === '' || host === bundle ? '' : uri;
}

// isFileURI reports whether uri is a file's rather than a link's.
export function isFileURI(uri: string | undefined): boolean {
  return uri !== undefined && uri.toLowerCase().startsWith('file:');
}

// openedName is name as one safe path component.
export function openedName(name: string): string {
  const clean = name.replace(/[\/\\\u0000-\u001f\u007f]/g, '_').trim();
  return clean === '' || clean === '.' || clean === '..' ? 'file' : clean;
}

// OpenedFiles imports documents one at a time, in the order they were opened,
// and delivers each one's copy. One that cannot be read is left out.
export class OpenedFiles {
  private readonly copy: (uri: string) => Promise<string>;
  private readonly deliver: (path: string) => void;
  private readonly failed: (error: Error) => void;
  private pending: string[] = [];
  private copying: boolean = false;

  constructor(copy: (uri: string) => Promise<string>, deliver: (path: string) => void,
    failed: (error: Error) => void) {
    this.copy = copy;
    this.deliver = deliver;
    this.failed = failed;
  }

  open(uris: string[]): void {
    this.pending = this.pending.concat(uris);
    if (!this.copying) {
      this.next();
    }
  }

  private next(): void {
    const uri = this.pending.shift();
    this.copying = uri !== undefined;
    if (uri === undefined) {
      return;
    }
    this.copy(uri).then((path: string) => {
      this.deliver(path);
      this.next();
    }).catch((e: Error) => {
      this.failed(e);
      this.next();
    });
  }
}
