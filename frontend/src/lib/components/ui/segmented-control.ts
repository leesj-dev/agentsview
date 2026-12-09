export interface SegmentedControlOption {
  value: string;
  label: string;
  title?: string;
  disabled?: boolean;
  /** Marks an option whose choice is a warning, such as a failed filter. */
  tone?: "danger";
}
