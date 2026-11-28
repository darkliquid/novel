// Package sync implements multi-author project synchronization for separate local
// working copies via either a shared synced folder hub (Dropbox/iCloud/NAS) or a
// Git remote, performing mandatory pre-sync snapshots, external human edit
// attribution stamping, and domain-aware 3-way merges.
package sync
