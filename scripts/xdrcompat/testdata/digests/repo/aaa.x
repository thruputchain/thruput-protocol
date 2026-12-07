program Early {
  version EarlyV1 {
    void early_ping(void) = 0;
  } = 1;
  version EarlyV2 {
    int early_get(int) = 1;
  } = 2;
} = 0x20000001;
