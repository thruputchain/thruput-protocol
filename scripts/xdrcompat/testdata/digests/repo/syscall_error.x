namespace hogd {
enum SyscallErrorCode {
  /// No error
  kSyscallErrorCodeNone = 0,
  kSyscallErrorCodeFault = 1,
  kSyscallErrorCodeNoSyscall = 0x2,
  kSyscallErrorCodeInvalidSyscallInput = 7
};
}
